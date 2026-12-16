// Command loadtest exercises the exam-taking path of a running Invigil.
//
//	LOADTEST_PASSWORD=... go run ./loadtest seed --config config.toml --candidates 200
//	LOADTEST_PASSWORD=... go run ./loadtest run  --url http://127.0.0.1:9000 --users 200
//
// "seed" writes test data straight into the database named by the config:
// a question category, an exam, a schedule open for a week, and candidates
// registered on it. "run" then signs each candidate in over HTTP and has
// them sit the exam the way a browser does: start, fetch and answer
// questions, post tracking figures, end.
//
// Only the standard library and Invigil's own packages are used. The
// candidates' password comes from the LOADTEST_PASSWORD environment
// variable; nothing secret is written to disk. See README.md.
package main

import (
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "seed":
		err = seed(os.Args[2:])
	case "run":
		err = run(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: loadtest seed|run [flags]   (run with -h after the command for its flags)")
	os.Exit(2)
}

// password returns the candidates' password from the environment.
func password() (string, error) {
	p := os.Getenv("LOADTEST_PASSWORD")
	if len(p) < 12 {
		return "", fmt.Errorf("set LOADTEST_PASSWORD to a throwaway password of at least 12 characters")
	}
	return p, nil
}
