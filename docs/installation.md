# Installation

Invigil is one binary with the web interface packed in. It needs PostgreSQL 14
or newer and nothing else.

::: tip First release coming soon
Prebuilt downloads are not published yet. Until then, run it with containers or
build it from source.
:::

## With containers

The quickest way to try it. `docker-compose.yml` runs Invigil and its
PostgreSQL together; you need only Docker or Podman.

```sh
git clone https://github.com/lebmatter/invigil.git
cd invigil

docker compose up --build -d     # or: podman compose up --build -d
docker compose logs install      # prints the one-time admin link
```

Open the link to set the admin password, then log in at
`http://localhost:9000`.

| Command | What it does |
|---|---|
| `docker compose logs -f app` | Server log. Outgoing mail is written here. |
| `docker compose up --build -d --force-recreate` | Rebuild after pulling new code. Data is kept. |
| `docker compose down` | Stop. Add `-v` to also delete the data. |

Optional settings go in a `.env` file next to `docker-compose.yml`:

```sh
INVIGIL_PORT=9000
INVIGIL_ADMIN_EMAIL=admin@example.com
INVIGIL_DB_PASSWORD=change-me
```

::: warning Development only
This compose file binds to `127.0.0.1` and uses a throwaway database password.
For a real site, follow [Deployment](/deployment).
:::

## From source

Requires Go 1.26 or newer and a PostgreSQL database with a user that owns it.

```sh
git clone https://github.com/lebmatter/invigil.git
cd invigil
make build                 # builds ./invigil with the assets packed in

./invigil --new-config     # writes config.toml; edit the [db] section
./invigil --install --admin-email you@example.com
./invigil
```

`--install` creates the tables, the default email and certificate templates and
the first admin, then prints a one-time link where that admin sets a password.
The link is valid for 7 days; treat it like a password until it is used.
Running `--install` again is safe: it prints a fresh link only while the
admin has no password yet.

The site is then at `http://localhost:9000`.

## Command-line flags

| Flag | What it does |
|---|---|
| `--config PATH` | Config file to read. Defaults to `config.toml`. |
| `--new-config` | Write a sample `config.toml` and exit. |
| `--install` | Create the schema and the first admin, then exit. |
| `--admin-email EMAIL` | The admin that `--install` creates. |
| `--upgrade` | Bring an older database up to this version, then exit. |
| `--version` | Print the version and exit. |

## Upgrading

1. Back up the database (and the uploads directory).
2. Replace the binary or image.
3. Run `./invigil --upgrade` once.
4. Start the server.

The server refuses to start while a migration is waiting. `--install --upgrade`
does whichever the database needs, which suits a deploy script. More in
[Deployment](/deployment#running-it).

## Next

- [Configuration](/configuration) to turn on email, storage, single sign-on, payments and AI
- [Your first exam](/first-exam) to see the whole flow once
