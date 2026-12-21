package core

import "testing"

func TestWithBaseURL(t *testing.T) {
	for _, tc := range []struct{ page, root, want string }{
		{`<html><HEAD><title>x</title>`, "https://x.test", `<html><HEAD><base href="https://x.test/"><title>x</title>`},
		{`<p>no head</p>`, "https://x.test", `<base href="https://x.test/"><p>no head</p>`},
		{`<head>`, `https://x.test/?a="b"`, `<head><base href="https://x.test/?a=&#34;b&#34;/">`},
		{`<head>`, "", `<head>`},
	} {
		if got := withBaseURL(tc.page, tc.root); got != tc.want {
			t.Errorf("withBaseURL(%q, %q) = %q, want %q", tc.page, tc.root, got, tc.want)
		}
	}
}
