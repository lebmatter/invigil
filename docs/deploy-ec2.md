# Deploying on EC2 with Docker Compose and nginx

One EC2 instance running Ubuntu 24.04. PostgreSQL and Invigil run in Docker
Compose; nginx runs on the host and terminates TLS. Commands run on the
server unless a step says otherwise. Replace `exams.example.com` with your
domain throughout.

See [Deployment](./deployment.md) for what each setting means and for
sizing.

## 1. The instance

| | Pilot (up to about 300 proctored) | About 1,000 proctored |
|---|---|---|
| Instance | `c7i.large` | `c7i.xlarge` |
| Root disk | gp3, 30 GB | gp3, 30 GB |
| Data disk (PostgreSQL and recordings) | gp3, 200 GB or more | Sized for your retention period (about 115 GB per two-hour exam of 1,000) |

Shared-CPU types (`t3`, `t4g`) are throttled under a long, steady load: use
them for trials, not exams.

- **Security group:** 80 and 443 open to the internet (it is a public
  site). SSH (22) from your own address only, or no SSH at all and SSM
  Session Manager instead. Never open 5432 or 9000.
- **Instance settings:** require IMDSv2. Attach the data disk as a second
  EBS volume.
- **Address:** attach an Elastic IP and point the domain's A record at it.

## 2. Prepare the host

```sh
sudo apt update && sudo apt install -y docker.io docker-compose-v2 nginx certbot git
sudo usermod -aG docker $USER        # then log out and back in

# The data disk at /srv/invigil. Check the device name with lsblk
# (often /dev/nvme1n1).
sudo mkfs.ext4 /dev/nvme1n1
sudo mkdir -p /srv/invigil
echo "UUID=$(sudo blkid -s UUID -o value /dev/nvme1n1) /srv/invigil ext4 defaults,nofail 0 2" | sudo tee -a /etc/fstab
sudo mount -a
sudo mkdir -p /srv/invigil/{postgres,data,backups}
sudo chown 65534:65534 /srv/invigil/data      # the app container runs as uid 65534

# Rotate container logs so they cannot fill the root disk.
echo '{"log-driver":"json-file","log-opts":{"max-size":"50m","max-file":"5"}}' | sudo tee /etc/docker/daemon.json
sudo systemctl restart docker
```

## 3. Get the code onto the server

- **If the server can clone the repository** (a read-only deploy key):

  ```sh
  git clone git@github.com:lebmatter/invigil.git /srv/invigil/app
  ```

- **If it cannot**, build the image on your own machine and copy it over.
  The compose files still need to be on the server.

  ```sh
  # On your machine
  docker build -t localhost/invigil:dev .
  docker save localhost/invigil:dev | ssh your-server docker load
  ```

## 4. Production compose override

`docker-compose.yml` is for development: `http://localhost`, a throwaway
database password, and MCP and the REST API on. Add this file next to it
as `/srv/invigil/app/docker-compose.prod.yml`:

```yaml
# Production overrides: docker-compose.yml + this file (COMPOSE_FILE in .env).
x-prod-env: &prod-env
  INVIGIL_APP__ROOT_URL: https://${INVIGIL_DOMAIN}
  # nginx on the host reaches the container from this network's gateway.
  INVIGIL_APP__TRUSTED_PROXIES: 172.30.0.1
  INVIGIL_SESSION__SECURE_COOKIES: "true"
  INVIGIL_SMTP__HOST: ${INVIGIL_SMTP_HOST}
  INVIGIL_SMTP__PORT: ${INVIGIL_SMTP_PORT:-587}
  INVIGIL_SMTP__USERNAME: ${INVIGIL_SMTP_USERNAME}
  INVIGIL_SMTP__PASSWORD: ${INVIGIL_SMTP_PASSWORD}
  INVIGIL_SMTP__FROM: ${INVIGIL_SMTP_FROM}
  INVIGIL_SMTP__TLS: ${INVIGIL_SMTP_TLS:-starttls}

services:
  db:
    command: ["postgres", "-c", "shared_buffers=1GB", "-c", "max_connections=100"]
    volumes:
      - /srv/invigil/postgres:/var/lib/postgresql/data
  install:
    environment: *prod-env
  app:
    environment: *prod-env
    volumes:
      - /srv/invigil/data:/data

networks:
  default:
    ipam:
      config:
        - subnet: 172.30.0.0/24
          gateway: 172.30.0.1
```

**Why the fixed subnet.** nginx reaches the app through the published
`127.0.0.1:9000` port, so the app sees every request coming from the
Docker network's gateway, not from loopback. Without `TRUSTED_PROXIES` set
to that gateway, every candidate shares one login limit (60 an hour). A
fixed subnet keeps the gateway's address the same. If your VPC already uses
172.30.0.0/16, pick another range and change both lines.

**Shared buffers.** Use `shared_buffers=512MB` on a `c7i.large` and `2GB`
on a `c7i.xlarge`.

Then write `/srv/invigil/app/.env` and run `chmod 600 .env`. It holds the
secrets: never commit it.

```sh
COMPOSE_FILE=docker-compose.yml:docker-compose.prod.yml
INVIGIL_DOMAIN=exams.example.com
INVIGIL_ADMIN_EMAIL=admin@example.com
INVIGIL_DB_PASSWORD=<generate: openssl rand -base64 32>
INVIGIL_MCP__ENABLED=false
INVIGIL_API__ENABLED=false
TZ=Asia/Kolkata
INVIGIL_SMTP_HOST=email-smtp.ap-south-1.amazonaws.com
INVIGIL_SMTP_USERNAME=<smtp user>
INVIGIL_SMTP_PASSWORD=<smtp password>
INVIGIL_SMTP_FROM=Invigil <noreply@example.com>
```

- **SMTP:** EC2 blocks outgoing port 25 by default. Use 587; Amazon SES
  works.
- **Database password:** PostgreSQL reads it only when it first creates
  its data folder. Choose it before the first start.

## 5. Start it

```sh
cd /srv/invigil/app
docker compose up --build -d
docker compose logs install               # the one-time link to set the admin password
curl -s http://127.0.0.1:9000/api/ping    # {"message":"pong"}
```

Treat the admin link like a password until it is used. A new link is
printed on every start.

## 6. TLS certificate

The stock nginx site already serves `/var/www/html` on port 80, so get the
certificate before writing the real nginx config:

```sh
sudo certbot certonly --webroot -w /var/www/html -d exams.example.com \
  --deploy-hook "systemctl reload nginx"
```

Renewals use the port 80 ACME location in the config below.

## 7. nginx

`/etc/nginx/conf.d/invigil.conf`, the rate limits and the static file
cache. Files in `conf.d` are already inside the `http` block.

```nginx
# Recording uploads are limited per signed-in session, not per address: a
# whole exam hall often shares one public address.
map $cookie_invigil_session $invigil_media_key {
    ""      $binary_remote_addr;
    default $cookie_invigil_session;
}
limit_req_zone  $invigil_media_key  zone=invigil_upload:20m rate=2r/s;
limit_conn_zone $invigil_media_key  zone=invigil_upload_conn:20m;
limit_req_zone  $binary_remote_addr zone=invigil_media_ip:20m rate=100r/s;
limit_req_status  429;
limit_conn_status 429;

proxy_cache_path /var/cache/nginx/invigil keys_zone=invigil_static:10m max_size=1g inactive=7d;
```

`/etc/nginx/sites-available/invigil`:

```nginx
server {
    listen 80;
    server_name exams.example.com;
    location /.well-known/acme-challenge/ { root /var/www/html; }
    location / { return 301 https://$host$request_uri; }
}

server {
    # HTTP/2, so the live event stream does not take one of the browser's
    # six connections to the site.
    listen 443 ssl http2;
    server_name exams.example.com;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_certificate     /etc/letsencrypt/live/exams.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/exams.example.com/privkey.pem;

    client_max_body_size 25m;

    location / {
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
    # Recording uploads stream through to storage as they arrive.
    location /api/media/upload/ {
        limit_req  zone=invigil_upload burst=20 nodelay;
        limit_req  zone=invigil_media_ip burst=500 nodelay;
        limit_conn invigil_upload_conn 4;
        client_max_body_size 11m;
        client_body_timeout 30s;
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_request_buffering off;
    }
    # Proctors' players fetch many recordings at once.
    location /api/media/recording/ {
        limit_req zone=invigil_media_ip burst=500 nodelay;
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_buffering off;
    }
    # Versioned static files, cached by nginx as Invigil's Cache-Control says.
    location /static/ {
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_cache invigil_static;
        proxy_cache_valid 200 1h;
        proxy_cache_use_stale updating error timeout;
        proxy_cache_lock on;
        gzip on;
        gzip_vary on;
        gzip_types application/javascript application/wasm text/css application/octet-stream;
    }
    # Live updates: long-lived, unbuffered.
    location /api/events {
        proxy_pass http://127.0.0.1:9000;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_http_version 1.1;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_read_timeout 1h;
    }
}
```

Enable it:

```sh
sudo rm /etc/nginx/sites-enabled/default
sudo ln -s /etc/nginx/sites-available/invigil /etc/nginx/sites-enabled/
sudo mkdir -p /var/cache/nginx/invigil && sudo chown www-data /var/cache/nginx/invigil
sudo nginx -t && sudo systemctl restart nginx
```

For many candidates at once, set `worker_connections 8192;` in
`/etc/nginx/nginx.conf` and raise nginx's open-file limit:

```sh
sudo systemctl edit nginx
# add:
#   [Service]
#   LimitNOFILE=65536
sudo systemctl restart nginx
```

## 8. Check it works

1. `https://exams.example.com/api/ping` answers pong.
2. Set the admin password from the link and sign in. If the browser drops
   the session cookie, check `INVIGIL_SESSION__SECURE_COOKIES`.
3. **Admin > Settings > Storage** shows the filesystem provider, with the
   disk under `/srv/invigil/data`.
4. Send yourself a password reset email to check SMTP.
5. Sit a short proctored exam yourself and check that the proctor sees the
   video. Exam networks must allow `https://cdn.jsdelivr.net`, or face
   tracking does not run.
6. Fail a login once, then look at `/audit` or the app log
   (`docker compose logs app`). It should show your address, not
   172.30.0.1. If it shows 172.30.0.1, `TRUSTED_PROXIES` does not match the
   gateway.

## 9. Backups and upgrades

Nightly database dump (`crontab -e`). Copy the dumps off the machine too,
for example to an S3 bucket.

```sh
0 2 * * * cd /srv/invigil/app && docker compose exec -T db pg_dump -U invigil -Fc invigil > /srv/invigil/backups/invigil-$(date +\%F).dump && find /srv/invigil/backups -mtime +14 -delete
```

- **Snapshots:** add an EBS snapshot policy (Data Lifecycle Manager) on the
  data disk. It holds the recordings.
- **Upgrade:** take a dump first, then:

  ```sh
  cd /srv/invigil/app && git pull && docker compose up --build -d
  ```

  The install step runs `--upgrade` on every start, so migrations apply
  on their own.

## Before real exams

- **Monitoring.** Invigil has no metrics endpoint yet. At least point an
  external uptime check at `/api/ping`, and set CloudWatch alarms on CPU
  and on how full the data disk is.
- **Size.** Until the load test with recordings has been run, keep to a
  pilot of about 100 candidates.
