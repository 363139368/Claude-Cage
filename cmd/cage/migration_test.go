//go:build !cage_cloud

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"github.com/Lee-xeo/Claude-Cage/internal/cage"
	"github.com/Lee-xeo/Claude-Cage/internal/guestprofile"
	"github.com/Lee-xeo/Claude-Cage/internal/vm"
	"github.com/Lee-xeo/Claude-Cage/shared/guestidentity"
)

type migrationFixture struct{ info vm.IdentityInfo }

func (s migrationFixture) CurrentIdentity(context.Context, string) (vm.IdentityInfo, error) {
	return s.info, nil
}
func (s migrationFixture) Shell(_ context.Context, _ string, options vm.ShellOpts) (int, error) {
	io.WriteString(options.Stdout, strings.Repeat("a", 32)+"\n")
	return 0, nil
}
func TestMigrationSnapshotAndOfflineBackup(t *testing.T) {
	id, err := guestidentity.New()
	if err != nil {
		t.Fatal(err)
	}
	p, err := guestprofile.New(guestprofile.Options{Hostname: id.Hostname})
	if err != nil {
		t.Fatal(err)
	}
	cfg := cage.DefaultConfig()
	cfg.ProxyURL = "socks5://private.example:8888"
	cfg.GuestProfile = p
	var buf bytes.Buffer
	source := migrationFixture{vm.IdentityInfo{Identity: id}}
	if err := migrationSnapshot(source, "current", cfg, &buf); err != nil {
		t.Fatal(err)
	}
	var snapshot struct{ Migration guestprofile.Migration }
	if json.Unmarshal(buf.Bytes(), &snapshot) != nil || snapshot.Migration.Hardware != *id || snapshot.Migration.MachineID != strings.Repeat("a", 32) || strings.Contains(buf.String(), "private.example") {
		t.Fatal("incorrect device snapshot")
	}
	dir := t.TempDir()
	for _, name := range []string{"disk", "basedisk", "proxy.yaml", "lima.yaml", "vz-identifier"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("contents-"+name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	inst := &vm.Instance{Status: vm.Running, Dir: dir}
	buf.Reset()
	const pass = "offline-test"
	if err := diskArchive(&buf, pass, inst, source.info, p); err == nil || buf.Len() != 0 {
		t.Fatal("live backup allowed")
	}
	inst.Status = vm.Stopped
	if err := diskArchive(&buf, pass, inst, source.info, p); err != nil {
		t.Fatal(err)
	}
	identity, err := age.NewScryptIdentity(pass)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := age.Decrypt(&buf, identity)
	if err != nil {
		t.Fatal(err)
	}
	compressed, err := gzip.NewReader(raw)
	if err != nil {
		t.Fatal(err)
	}
	defer compressed.Close()
	archive := tar.NewReader(compressed)
	got := map[string]string{}
	for {
		h, err := archive.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(archive)
		if err != nil {
			t.Fatal(err)
		}
		got[h.Name] = string(data)
	}
	if _, err := io.Copy(io.Discard, compressed); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || !strings.Contains(got["device.json"], id.UUID) || got["disk"] != "contents-disk" || got["basedisk"] != "contents-basedisk" || got["vz-identifier"] != "contents-vz-identifier" {
		t.Fatal("archive contents differ from disk backup selection")
	}
}
