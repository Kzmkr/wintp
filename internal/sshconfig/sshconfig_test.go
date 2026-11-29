package sshconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	extra := filepath.Join(dir, "extra.conf")
	os.WriteFile(extra, []byte("Host inc\n  HostName 10.0.0.9\n"), 0o600)

	cfg := filepath.Join(dir, "config")
	os.WriteFile(cfg, []byte(`# comment
Host coder-*
    User nobody
Host web db
    HostName %h.example.com
    User root
    IdentityFile ~/.ssh/id_test
Host db
    Port 2222
    User ignored
Include `+extra+`
Host *
    User fallback
    Port=22
`), 0o600)

	hosts, err := Load(cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Host{}
	for _, h := range hosts {
		got[h.Alias] = h
	}
	if len(hosts) != 3 {
		t.Fatalf("want 3 hosts, got %+v", hosts)
	}
	home, _ := os.UserHomeDir()
	web := got["web"]
	if web.HostName != "web.example.com" || web.User != "root" || web.Port != "22" ||
		web.IdentityFile != filepath.Join(home, ".ssh", "id_test") {
		t.Errorf("web = %+v", web)
	}
	if db := got["db"]; db.Port != "2222" || db.User != "root" {
		t.Errorf("db = %+v", db)
	}
	if inc := got["inc"]; inc.HostName != "10.0.0.9" || inc.User != "fallback" {
		t.Errorf("inc = %+v", inc)
	}
}

func TestMissingFile(t *testing.T) {
	hosts, err := Load(filepath.Join(t.TempDir(), "nope"))
	if err != nil || hosts != nil {
		t.Fatalf("got %v, %v", hosts, err)
	}
}
