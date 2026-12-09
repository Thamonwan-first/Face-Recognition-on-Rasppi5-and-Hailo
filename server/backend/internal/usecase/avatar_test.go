package usecase

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAvatarBaseName(t *testing.T) {
	cases := []struct {
		name   string
		userID string
		empID  string
		want   string
	}{
		{name: "uses employee id", userID: "uuid-1", empID: "1001", want: "1001"},
		{name: "trims whitespace", userID: "uuid-1", empID: "  EMP-02  ", want: "EMP-02"},
		{name: "sanitizes slashes and dots", userID: "uuid-1", empID: "../EMP/03", want: "EMP_03"},
		{name: "falls back to user id when empty", userID: "uuid-1", empID: "", want: "uuid-1"},
		{name: "falls back to user id when only punctuation", userID: "uuid-1", empID: "../..", want: "uuid-1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := avatarBaseName(tc.userID, tc.empID); got != tc.want {
				t.Fatalf("avatarBaseName(%q, %q) = %q, want %q", tc.userID, tc.empID, got, tc.want)
			}
		})
	}
}

func TestSaveAndRenameAvatarFile(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	tmpDir := t.TempDir()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	url, err := saveAvatarFile("uuid-123", "1001", []byte("jpeg-bytes"))
	if err != nil {
		t.Fatalf("saveAvatarFile: %v", err)
	}
	if url != "/api/uploads/avatars/1001.jpg" {
		t.Fatalf("unexpected PhotoURL: %q", url)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "data/uploads/avatars/1001.jpg")); err != nil {
		t.Fatalf("expected 1001.jpg on disk: %v", err)
	}

	renamedURL := renameAvatarIfNeeded(url, "uuid-123", "2002")
	if renamedURL != "/api/uploads/avatars/2002.jpg" {
		t.Fatalf("unexpected renamed PhotoURL: %q", renamedURL)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "data/uploads/avatars/2002.jpg")); err != nil {
		t.Fatalf("expected 2002.jpg on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tmpDir, "data/uploads/avatars/1001.jpg")); !os.IsNotExist(err) {
		t.Fatalf("expected 1001.jpg to be moved")
	}
}
