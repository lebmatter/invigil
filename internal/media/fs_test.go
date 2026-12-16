package media

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFS(t *testing.T) {
	if _, err := NewFS(""); err == nil {
		t.Fatal("empty directory accepted")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "nested", "uploads")
	fs, err := NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fs.Provider() != "filesystem" {
		t.Fatalf("provider = %s", fs.Provider())
	}

	if err := fs.Put("a.png", []byte("data"), "image/png"); err != nil {
		t.Fatal(err)
	}
	got, err := fs.Get("a.png")
	if err != nil || string(got) != "data" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	// Overwrite replaces the content and leaves no temporary files behind.
	if err := fs.Put("a.png", []byte("new"), "image/png"); err != nil {
		t.Fatal(err)
	}
	got, _ = fs.Get("a.png")
	entries, _ := os.ReadDir(dir)
	if string(got) != "new" || len(entries) != 1 {
		t.Fatalf("after overwrite: %q, %d files", got, len(entries))
	}

	if err := fs.Delete("a.png"); err != nil {
		t.Fatal(err)
	}
	if err := fs.Delete("a.png"); err != nil {
		t.Fatalf("deleting a missing file: %v", err)
	}
	if _, err := fs.Get("a.png"); err == nil {
		t.Fatal("read a deleted file")
	}

	// Names can never leave the directory.
	secret := filepath.Join(root, "secret.txt")
	if err := os.WriteFile(secret, []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "../secret.txt", "../../secret.txt", "/etc/passwd", "sub/a.png", ".hidden", ".."} {
		if err := fs.Put(name, []byte("x"), ""); err == nil {
			t.Errorf("Put(%q) accepted", name)
		}
		if _, err := fs.Get(name); err == nil {
			t.Errorf("Get(%q) accepted", name)
		}
		if err := fs.Delete(name); err == nil {
			t.Errorf("Delete(%q) accepted", name)
		}
	}
	if b, _ := os.ReadFile(secret); string(b) != "s" {
		t.Fatal("a file outside the upload directory was changed")
	}
}
