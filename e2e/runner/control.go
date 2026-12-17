package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"

	"golang.org/x/crypto/bcrypt"
)

// The control API is what the tests use for the few things a browser cannot
// do through the site. It listens on this machine only and works on the
// throwaway database of the run, nothing else.
//
//	POST /sql        {"query": "...", "args": [...]}   -> {"rows": [...], "affected": n}
//	POST /password   {"email": "...", "password": "..."}
//	GET  /mail?to=   the emails queued for an address, newest first
//	POST /ai/chat/completions   the fake AI provider (fakeai.go)
func controlHandler(db *sql.DB, lo *log.Logger) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /sql", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Query string `json:"query"`
			Args  []any  `json:"args"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Query == "" {
			fail(w, http.StatusBadRequest, "send {query, args}")
			return
		}
		rows, affected, err := query(db, in.Query, in.Args)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		reply(w, map[string]any{"rows": rows, "affected": affected})
	})

	mux.HandleFunc("POST /password", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Email == "" || in.Password == "" {
			fail(w, http.StatusBadRequest, "send {email, password}")
			return
		}
		if err := setPassword(db, in.Email, in.Password); err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		reply(w, map[string]any{"ok": true})
	})

	mux.HandleFunc("GET /mail", func(w http.ResponseWriter, r *http.Request) {
		rows, _, err := query(db,
			`SELECT id, recipient, subject, body FROM email_outbox WHERE LOWER(recipient) = LOWER($1) ORDER BY id DESC`,
			[]any{r.URL.Query().Get("to")})
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		// Links are what the tests are after: list them next to each mail.
		for _, m := range rows {
			body, _ := m["body"].(string)
			m["links"] = linkRe.FindAllString(body, -1)
		}
		reply(w, map[string]any{"mails": rows})
	})

	mux.HandleFunc("POST /ai/chat/completions", fakeAI(lo))
	return mux
}

var linkRe = regexp.MustCompile(`https?://[^\s"'<>]+`)

// query runs one statement. A statement that returns rows gives them as
// objects keyed by column; any other gives the number of rows it changed.
func query(db *sql.DB, q string, args []any) ([]map[string]any, int64, error) {
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, 0, err
	}
	out := []map[string]any{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, 0, err
		}
		row := map[string]any{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				row[c] = string(b)
			} else {
				row[c] = vals[i]
			}
		}
		out = append(out, row)
	}
	return out, int64(len(out)), rows.Err()
}

// setPassword gives an existing user a password, hashed the way the server
// hashes them (bcrypt), at the lowest cost to keep the tests quick.
func setPassword(db *sql.DB, email, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.MinCost)
	if err != nil {
		return err
	}
	res, err := db.Exec(`UPDATE users SET password_hash = $1 WHERE LOWER(email) = LOWER($2)`, string(hash), email)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("no user %s", email)
	}
	return nil
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
