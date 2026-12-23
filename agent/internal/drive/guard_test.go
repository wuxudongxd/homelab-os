package drive

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"homelab-agent/internal/config"
)

func TestIsProtectedRelPath(t *testing.T) {
	blocked := []struct {
		rootID string
		rel    string
	}{
		{"nvme", "/apps"},
		{"nvme", "/apps/openlist"},
		{"nvme", "/apps/openlist/safe.txt"},
		{"nvme", "/apps/openlist/data/data.db"},
		{"nvme", "/apps/openlist/config.json"},
		{"nvme", "/apps/hl-home/auth.json"},
		{"nvme", "/apps/homeassistant/.storage/auth"},
		{"nvme", "/apps/caddy/Caddyfile"},
		{"nvme", "/apps/docker/daemon.json"},
		{"nvme", "/docker/volumes"},
		{"nvme", "/hl-home/site.json"},
		{"nvme", "/openlist/data/data.db"},
		{"sata", "/media/.env"},
		{"sata", "/media/.env.local"},
		{"sata", "/media/.ENV.production"},
		{"sata", "/media/secret.db"},
		{"sata", "/media/secret.db-wal"},
		{"sata", "/media/secret.db-shm"},
		{"sata", "/media/app.sqlite"},
		{"sata", "/media/app.sqlite3"},
		{"sata", "/keys/id_rsa"},
		{"sata", "/keys/id_rsa.pub"},
		{"sata", "/keys/id_ed25519"},
		{"sata", "/keys/id_ed25519.pub"},
		{"sata", "/keys/id_ecdsa"},
		{"sata", "/keys/id_ecdsa_sk.pub"},
		{"sata", "/keys/authorized_keys"},
		{"sata", "/keys/known_hosts"},
		{"sata", "/certs/tls.key"},
		{"sata", "/certs/cert.pem"},
		{"sata", "/certs/bundle.p12"},
		{"sata", "/certs/client.pfx"},
		{"sata", "/media/config.json"},
		{"sata", "/media/auth.json"},
		{"sata", "/media/Caddyfile"},
		{"sata", "/media/site.json"},
		{"sata", "/media/aliases.json"},
		{"sata", "/media/notify.json"},
		{"sata", "/media/.storage"},
		{"sata", "/media/.storage/secret"},
	}
	for _, tc := range blocked {
		if !IsProtectedRelPath(Root{ID: tc.rootID}, tc.rel) {
			t.Errorf("IsProtectedRelPath(%q, %q) = false, want true", tc.rootID, tc.rel)
		}
	}

	allowed := []struct {
		rootID string
		rel    string
	}{
		{"nvme", "/"},
		{"nvme", "/media/movie.mp4"},
		{"nvme", "/backups/notes.txt"},
		{"nvme", "/downloads/archive.tar.gz"},
		{"sata", "/photos/2026/a.jpg"},
		{"sata", "/media/movie.mp4"},
		{"sata", "/backups/notes.txt"},
		{"sata", "/downloads/archive.tar.gz"},
	}
	for _, tc := range allowed {
		if IsProtectedRelPath(Root{ID: tc.rootID}, tc.rel) {
			t.Errorf("IsProtectedRelPath(%q, %q) = true, want false", tc.rootID, tc.rel)
		}
	}
}

func TestResolveSafeDrivePathTraversalSymlinkAndSecrets(t *testing.T) {
	tmp := t.TempDir()
	nvme := filepath.Join(tmp, "nvme")
	outside := filepath.Join(tmp, "outside")
	for _, d := range []string{
		filepath.Join(nvme, "media"),
		filepath.Join(nvme, "backups"),
		filepath.Join(nvme, "downloads"),
		filepath.Join(nvme, "apps", "hl-home", "audit"),
		filepath.Join(nvme, "apps", "openlist", "data"),
		outside,
	} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(nvme, "media", "movie.mp4"),
		filepath.Join(nvme, "backups", "notes.txt"),
		filepath.Join(nvme, "downloads", "archive.tar.gz"),
		filepath.Join(nvme, "media", ".env"),
		filepath.Join(nvme, "media", "secret.db"),
		filepath.Join(nvme, "media", "id_rsa"),
		filepath.Join(nvme, "media", "config.json"),
		filepath.Join(nvme, "apps", "openlist", "data", "data.db"),
		filepath.Join(nvme, "apps", "openlist", "config.json"),
		filepath.Join(nvme, "apps", "hl-home", "auth.json"),
		filepath.Join(nvme, "apps", "hl-home", "audit", "audit-2026-12-21.jsonl"),
		filepath.Join(outside, "escape.txt"),
	} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "escape.txt"), filepath.Join(nvme, "media", "escape.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(nvme, "apps", "hl-home", "auth.json"), filepath.Join(nvme, "media", "secret-link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(nvme, "apps"), filepath.Join(nvme, "apps-link")); err != nil {
		t.Fatal(err)
	}

	roots := []Root{{ID: "nvme", MountPoint: nvme, Label: "NVMe"}}

	if _, _, _, _, status, _ := ResolveSafeDrivePath(roots, "unknown", "/"); status != http.StatusBadRequest {
		t.Fatalf("unknown root status = %d, want 400", status)
	}
	if _, _, _, _, status, _ := ResolveSafeDrivePath(roots, "nvme", "/media/\x00bad"); status != http.StatusBadRequest {
		t.Fatalf("nul byte status = %d, want 400", status)
	}
	if _, _, _, _, status, _ := ResolveSafeDrivePath(roots, "nvme", "/media/../apps"); status != http.StatusForbidden {
		t.Fatalf("traversal status = %d, want 403", status)
	}
	if _, _, _, _, status, _ := ResolveSafeDrivePath(roots, "nvme", "/media/escape.txt"); status != http.StatusForbidden {
		t.Fatalf("symlink escape status = %d, want 403", status)
	}
	for _, secret := range []string{
		"/media/secret-link.txt",
		"/apps",
		"/apps-link",
		"/apps/hl-home/auth.json",
		"/apps/openlist/data/data.db",
		"/apps/openlist/config.json",
		"/media/.env",
		"/media/secret.db",
		"/media/id_rsa",
		"/media/config.json",
	} {
		if _, _, _, _, status, _ := ResolveSafeDrivePath(roots, "nvme", secret); status != http.StatusNotFound {
			t.Fatalf("secret %s status = %d, want 404", secret, status)
		}
	}

	for _, safe := range []string{"/media/movie.mp4", "/backups/notes.txt", "/downloads/archive.tar.gz"} {
		root, base, target, clean, status, msg := ResolveSafeDrivePath(roots, "nvme", safe)
		if status != 0 || msg != "" || root.ID != "nvme" || clean != safe || !IsSubpath(base, target) {
			t.Fatalf("safe path %s failed: status=%d msg=%q clean=%q target=%q", safe, status, msg, clean, target)
		}
	}
	if _, _, _, _, status, _ := WritableDriveDir(roots, "nvme", "/apps-link", map[string]bool{}); status != http.StatusForbidden {
		t.Fatalf("symlink to /apps write status = %d, want 403", status)
	}
}

func TestWritableDriveDirAndMounts(t *testing.T) {
	tmp := t.TempDir()
	sata := filepath.Join(tmp, "sata")
	if err := os.MkdirAll(filepath.Join(sata, "dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	realSata, err := filepath.EvalSymlinks(sata)
	if err != nil {
		t.Fatal(err)
	}
	roots := []Root{{ID: "sata", MountPoint: realSata, RequireMount: true}}

	if _, _, _, _, status, _ := WritableDriveDir(roots, "sata", "/dir", map[string]bool{}); status != http.StatusServiceUnavailable {
		t.Fatalf("unmounted status = %d, want 503", status)
	}
	mounts := map[string]bool{realSata: true, filepath.Join(realSata, "dir"): true}
	if !ContainsMount(realSata, mounts) {
		t.Fatal("expected ContainsMount true for parent of nested mount")
	}
	if _, _, _, _, status, _ := WritableDriveDir(roots, "sata", "/dir", mounts); status != http.StatusForbidden {
		t.Fatalf("nested mount status = %d, want 403", status)
	}
	if _, _, _, _, status, _ := WritableDriveDir(roots, "sata", "/dir", map[string]bool{realSata: true}); status != 0 {
		t.Fatalf("writable dir status = %d, want 0", status)
	}
}

func TestRootsFromSiteAndHelpers(t *testing.T) {
	if got := RootsFromSite(nil); len(got) != 0 {
		t.Fatalf("nil site roots = %d, want 0 (fail-closed neutral default)", len(got))
	}
	site := &config.SiteConfig{
		DriveRoots: []config.DriveRoot{
			{Key: "custom", Path: t.TempDir(), Label: "Custom", RequireMount: false},
		},
	}
	roots := RootsFromSite(site)
	if len(roots) != 1 || roots[0].ID != "custom" {
		t.Fatalf("unexpected custom roots: %+v", roots)
	}
	built := BuildFileRoots(roots)
	if len(built) != 1 || !built[0].Exists {
		t.Fatalf("expected existing root from BuildFileRoots: %+v", built)
	}
	if !IsValidFileName("report-2026.pdf") || IsValidFileName("..") || IsValidFileName("a/b") || IsValidFileName("bad\x00name") {
		t.Fatal("IsValidFileName mismatch")
	}
	if ClassifyPreviewKind("jpg") != "image" || SafeInlineMime("pdf") != "application/pdf" || SafeInlineMime("html") != "" {
		t.Fatal("preview/mime classification mismatch")
	}
}

func TestFnOSSubdirMountPointAndProtectedPaths(t *testing.T) {
	tmp := t.TempDir()
	realTmp, err := filepath.EvalSymlinks(tmp)
	if err != nil {
		t.Fatal(err)
	}
	vol1Mount := filepath.Join(realTmp, "vol1")
	vol1Base := filepath.Join(vol1Mount, "1000")
	for _, d := range []string{
		filepath.Join(vol1Base, "Photos"),
		filepath.Join(vol1Base, "Docker", "Gateway", "secrets"),
		filepath.Join(vol1Base, ".@#local"),
		filepath.Join(vol1Base, "@snapshot"),
		filepath.Join(vol1Base, "nested-mnt", "sub"),
		filepath.Join(vol1Base, "nested-prot", "vault"),
	} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{
		filepath.Join(vol1Base, "Photos", "trip.jpg"),
		filepath.Join(vol1Base, "Docker", "Gateway", "secrets", "caddy.env"),
		filepath.Join(vol1Base, ".@#local", "meta.txt"),
		filepath.Join(vol1Base, "@snapshot", "snap.txt"),
		filepath.Join(vol1Base, "Photos", "secrets", "token.txt"),
	} {
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	site := &config.SiteConfig{
		StorageMounts: config.StorageMountsConfig{
			PrimaryMount:  vol1Mount,
			RouterDataDir: filepath.Join(vol1Base, "Docker", "HomeLabOS"),
		},
		DriveRoots: []config.DriveRoot{
			{
				Key:            "vol1",
				Label:          "Volume 1",
				Path:           vol1Base,
				MountPoint:     vol1Mount,
				Filesystem:     "btrfs",
				RequireMount:   true,
				ProtectedPaths: []string{"Docker", ".@#local", "nested-prot/vault"},
			},
		},
	}
	site.Normalize()
	roots := RootsFromSite(site)
	if len(roots) != 1 || roots[0].EffectiveMountPoint() != vol1Mount {
		t.Fatalf("unexpected fnOS roots: %+v", roots)
	}

	// 1. Subdir root (/vol1/1000) MUST succeed when /vol1 (NOT /vol1/1000) is in /proc/mounts.
	mounts := map[string]bool{vol1Mount: true}
	if _, _, _, _, status, msg := WritableDriveDir(roots, "vol1", "/Photos", mounts); status != 0 {
		t.Fatalf("writable /Photos on mounted /vol1 failed: status=%d msg=%q", status, msg)
	}
	// 2. Unmounted /vol1 MUST fail closed with 503.
	if _, _, _, _, status, _ := WritableDriveDir(roots, "vol1", "/Photos", map[string]bool{}); status != http.StatusServiceUnavailable {
		t.Fatalf("unmounted /vol1 status = %d, want 503", status)
	}
	// 3. Nested mount strictly inside /vol1/1000 MUST still be rejected with 403.
	nestedMounts := map[string]bool{vol1Mount: true, filepath.Join(vol1Base, "nested-mnt"): true}
	if _, _, _, _, status, _ := WritableDriveDir(roots, "vol1", "/nested-mnt/sub", nestedMounts); status != http.StatusForbidden {
		t.Fatalf("nested mount status = %d, want 403", status)
	}
	// 4. Protected paths (Docker, .@#local, @*, secrets, case-insensitive) MUST be hidden (404 on read) and forbidden (403 on write).
	for _, blocked := range []string{
		"/Docker",
		"/docker",
		"/Docker/Gateway/secrets/caddy.env",
		"/.@#local",
		"/.@#local/meta.txt",
		"/@snapshot",
		"/@snapshot/snap.txt",
		"/Photos/secrets/token.txt",
		"/nested-prot/vault",
	} {
		if !IsProtectedRelPath(roots[0], blocked) {
			t.Errorf("IsProtectedRelPath(%q) = false, want true", blocked)
		}
		if _, _, _, _, status, _ := ResolveSafeDrivePath(roots, "vol1", blocked); status != http.StatusNotFound {
			t.Errorf("ResolveSafeDrivePath(%q) = %d, want 404", blocked, status)
		}
		if _, _, _, _, status, _ := WritableDriveDir(roots, "vol1", blocked, mounts); status != http.StatusForbidden {
			t.Errorf("WritableDriveDir(%q) = %d, want 403", blocked, status)
		}
	}
	// 5. Deleting/renaming ancestor of a configured protected path MUST be blocked.
	if !ProtectedEntry(roots[0], "/", "nested-prot") {
		t.Fatal("ancestor of configured protected path must be protected from delete/rename")
	}
	// 6. Normal user file read succeeds.
	if _, _, _, _, status, msg := ResolveSafeDrivePath(roots, "vol1", "/Photos/trip.jpg"); status != 0 {
		t.Fatalf("normal file read failed: status=%d msg=%q", status, msg)
	}
}
