# Load test

Exercises the exam-taking path of a running Invigil the way browsers do:
sign in, start the exam, fetch and answer questions, post tracking figures,
end. It is a small Go program that uses only the standard library and
Invigil's own packages.

Run it against a local or disposable test deployment, never production: the
seed step writes users, an exam and a schedule into the database.

## 1. Seed

From the repository root, with the schema installed (`./invigil --install`):

```sh
export LOADTEST_PASSWORD='<a throwaway password, 12+ characters>'
go run ./loadtest seed --config config.toml --candidates 200 --questions 20
```

This creates a category, an exam (proctoring off), a schedule that is open
for a week, and the candidates, all tagged `Load Test <timestamp>`, and
writes `loadtest/candidates.csv` (email and submission id; no passwords).

- The password is read from `LOADTEST_PASSWORD` and is never written to disk.
- Candidates get addresses under `loadtest.invalid`, which cannot receive mail.
- The seed refuses a database that is not on this machine unless
  `--allow-remote-db` is given. Only use that for a disposable test database.

## 2. Run

Start the server, then:

```sh
go run ./loadtest run --url http://127.0.0.1:9000 --users 200 --ramp 1m --sit 5m
```

| flag | default | meaning |
|---|---|---|
| `--users` | all | candidates to simulate |
| `--ramp` | 30s | time over which they sign in |
| `--sit` | 2m | how long each stays in the exam |
| `--think-min`, `--think-max` | 5s, 20s | pause before answering a question |
| `--tracking` | 15s | interval between tracking posts, `0` for none |

At the end it prints requests, errors and p50/p95/p99/max latency per
endpoint, and exits non-zero if any request failed. Ctrl-C stops early and
still prints the table.

## Notes

- A candidate can sit the exam once: seed again for another run.
- Signing in costs a bcrypt check per candidate by design, so a short
  `--ramp` with many users measures mostly that. Use a ramp that matches how
  an exam really starts.
- Recording uploads are not simulated yet. In production every webcam chunk
  and screenshot passes through Invigil (about 16 KB a second per
  proctored candidate), so a run without them understates the load of a
  proctored exam.
- Everything runs in one process on one machine. For very large runs, start
  the tool on several machines with different slices of the candidate file.
- To clean up afterwards, drop the test database, or delete the exam and
  category tagged `Load Test <timestamp>` in the studio and the
  `@loadtest.invalid` users in Admin.
