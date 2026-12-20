package core

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestSEBJSON(t *testing.T) {
	s := sebSettings{
		"originatorVersion":    "SEB_OSX_3.7",
		"startURL":             "https://x.test/seb/t/start",
		"allowQuit":            true,
		"URLFilterEnable":      false,
		"browserUserAgent":     0,
		"proxies":              sebSettings{},
		"embeddedCertificates": []any{},
		"permittedProcesses":   []any{sebSettings{"title": "Calc", "active": true}},
		`URLFilterRules`:       []any{sebSettings{"expression": `ws:\localhost`}},
	}
	var b strings.Builder
	sebJSON(&b, s)
	// Keys case-insensitively sorted, nested dictionaries too; empty
	// dictionaries and originatorVersion left out; nothing escaped.
	want := `{"allowQuit":true,"browserUserAgent":0,"embeddedCertificates":[],` +
		`"permittedProcesses":[{"active":true,"title":"Calc"}],"startURL":"https://x.test/seb/t/start",` +
		`"URLFilterEnable":false,"URLFilterRules":[{"expression":"ws:\localhost"}]}`
	if b.String() != want {
		t.Fatalf("SEB-JSON\n got %s\nwant %s", b.String(), want)
	}
	h := sha256.Sum256([]byte(want))
	if s.ConfigKey() != hex.EncodeToString(h[:]) {
		t.Fatal("the Config Key is the SHA-256 of the SEB-JSON")
	}
}

func TestSEBSettings(t *testing.T) {
	a := newSEBSettings("https://x.test", "tok1", true)
	if a["startURL"] != "https://x.test/seb/tok1/start" || a["quitURL"] != "https://x.test/seb/quit" {
		t.Fatalf("urls: %v %v", a["startURL"], a["quitURL"])
	}
	if a["allowVideoCapture"] != true || newSEBSettings("https://x.test", "tok1", false)["allowVideoCapture"] != false {
		t.Fatal("the camera follows video proctoring")
	}
	// Each launch has its own key; the same launch always the same one.
	if a.ConfigKey() == newSEBSettings("https://x.test", "tok2", true).ConfigKey() ||
		a.ConfigKey() != newSEBSettings("https://x.test", "tok1", true).ConfigKey() {
		t.Fatal("config key must follow the settings")
	}

	p := string(sebSettings{"startURL": "https://x.test/?a=1&b=<2>", "allowQuit": true, "n": 3,
		"list": []any{"x"}}.Plist())
	for _, part := range []string{
		`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"`,
		"<dict>\n\t<key>allowQuit</key>\n\t<true/>\n\t<key>list</key>\n\t<array>\n\t\t<string>x</string>\n\t</array>\n\t<key>n</key>\n\t<integer>3</integer>\n",
		"<string>https://x.test/?a=1&amp;b=&lt;2&gt;</string>",
	} {
		if !strings.Contains(p, part) {
			t.Fatalf("plist lacks %q:\n%s", part, p)
		}
	}
}
