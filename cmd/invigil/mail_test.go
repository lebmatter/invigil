package main

import "testing"

func TestIsLoopbackURL(t *testing.T) {
	for root, want := range map[string]bool{
		"http://localhost:9000":     true,
		"http://app.localhost":      true,
		"http://127.0.0.1:9000":     true,
		"http://[::1]:9000":         true,
		"https://exams.example.com": false,
		"http://10.0.0.5:9000":      false,
		"http://localhost.evil.com": false,
		"::not a url":               false,
	} {
		if got := isLoopbackURL(root); got != want {
			t.Errorf("%s: %v, want %v", root, got, want)
		}
	}
}
