package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"mihombreng/pkg/config"
)

type tarEntry struct {
	name     string
	typeflag byte
	linkname string
	body     string
}

func makeArchive(t *testing.T, entries []tarEntry) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typeflag, Linkname: e.linkname, Mode: 0644}
		if e.typeflag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func restoreService(t *testing.T) (*Service, string) {
	t.Helper()
	root := t.TempDir()
	cfg := &config.Config{
		Mihomo: config.MihomoConfig{WorkingDir: root, ConfigPath: filepath.Join(root, "configs", "config.yaml")},
		Backup: config.BackupConfig{BackupDir: filepath.Join(root, "backups")},
	}
	return NewService(cfg, filepath.Join(root, "mihombreng.yaml")), root
}

func TestRestoreRejectsTraversalAndLinks(t *testing.T) {
	cases := map[string][]tarEntry{
		"traversal": {
			{name: "root/../evil.txt", typeflag: tar.TypeReg, body: "x"},
		},
		"sibling prefix": {
			{name: "root/../root-evil/evil.txt", typeflag: tar.TypeReg, body: "x"},
		},
		"absolute": {
			{name: "/etc/cron.d/evil", typeflag: tar.TypeReg, body: "x"},
		},
		"symlink": {
			{name: "root/link", typeflag: tar.TypeSymlink, linkname: "/etc"},
			{name: "root/link/evil", typeflag: tar.TypeReg, body: "x"},
		},
		"hardlink": {
			{name: "root/hard", typeflag: tar.TypeLink, linkname: "/etc/passwd"},
		},
		"unknown root": {
			{name: "etc/passwd", typeflag: tar.TypeReg, body: "x"},
		},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			svc, root := restoreService(t)
			if err := svc.restoreFromPath(makeArchive(t, entries)); err == nil {
				t.Fatalf("restore of %s archive should fail", name)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(root), "evil.txt")); err == nil {
				t.Fatal("file escaped restore root")
			}
		})
	}
}

func TestRestoreNormalAndSymlinkDestination(t *testing.T) {
	svc, root := restoreService(t)
	// Pre-existing symlink at destination pointing outside must not be
	// written through.
	outside := filepath.Join(t.TempDir(), "victim.txt")
	if err := os.WriteFile(outside, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "mihombreng.yaml")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	archive := makeArchive(t, []tarEntry{
		{name: "root/mihombreng.yaml", typeflag: tar.TypeReg, body: "restored"},
		{name: "root/configs/config.yaml", typeflag: tar.TypeReg, body: "port: 7890"},
	})
	if err := svc.restoreFromPath(archive); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(outside)
	if string(data) != "original" {
		t.Fatal("restore wrote through destination symlink")
	}
	data, _ = os.ReadFile(filepath.Join(root, "mihombreng.yaml"))
	if string(data) != "restored" {
		t.Fatalf("restored content = %q", data)
	}
	info, _ := os.Stat(filepath.Join(root, "mihombreng.yaml"))
	if info.Mode().Perm() != 0600 {
		t.Errorf("restored file mode = %o, want 600", info.Mode().Perm())
	}
}

func TestGetRemoteTargetsMasksPassword(t *testing.T) {
	cfg := &config.Config{Backup: config.BackupConfig{Targets: []config.RemoteBackupTarget{
		{Name: "dav", Type: "webdav", URL: "https://dav.example.com", Username: "u", Password: "pw-value", Enabled: true},
	}}}
	svc := NewService(cfg, "")
	targets := svc.GetRemoteTargets()
	if len(targets) != 1 || targets[0].Password != config.MaskedSecret {
		t.Fatalf("password not masked: %+v", targets)
	}
}

func TestGetBackupPathRejectsSymlinkEscape(t *testing.T) {
	svc, root := restoreService(t)
	backupDir := filepath.Join(root, "backups")
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "x.tar.gz")
	if err := os.WriteFile(outside, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(backupDir, "evil.tar.gz")); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err := svc.GetBackupPath("evil.tar.gz"); err == nil {
		t.Fatal("symlinked backup escaping backup dir accepted")
	}
	if _, err := svc.GetBackupPath("../mihombreng.yaml"); err == nil {
		t.Fatal("traversal backup filename accepted")
	}
}
