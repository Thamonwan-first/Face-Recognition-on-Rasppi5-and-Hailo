package usecase

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const avatarDir = "data/uploads/avatars"
const avatarURLPrefix = "/api/uploads/avatars/"

// avatarBaseName returns a filesystem-safe base name preferring employeeID and falling back to userID.
func avatarBaseName(userID, employeeID string) string {
	trimmed := strings.TrimSpace(employeeID)
	if trimmed != "" {
		var b strings.Builder
		for _, r := range trimmed {
			switch {
			case r >= 'a' && r <= 'z',
				r >= 'A' && r <= 'Z',
				r >= '0' && r <= '9',
				r == '-', r == '_':
				b.WriteRune(r)
			default:
				b.WriteByte('_')
			}
		}
		if safe := strings.Trim(b.String(), "_"); safe != "" && safe != "." && safe != ".." {
			return safe
		}
	}
	return userID
}

// saveAvatarFile stores imgBytes under data/uploads/avatars/<employeeID|userID>.jpg and returns its PhotoURL.
func saveAvatarFile(userID, employeeID string, imgBytes []byte) (string, error) {
	if len(imgBytes) == 0 {
		return "", nil
	}
	if err := os.MkdirAll(avatarDir, 0755); err != nil {
		return "", err
	}
	fileName := fmt.Sprintf("%s.jpg", avatarBaseName(userID, employeeID))
	if err := os.WriteFile(filepath.Join(avatarDir, fileName), imgBytes, 0644); err != nil {
		return "", err
	}
	return avatarURLPrefix + fileName, nil
}

// renameAvatarIfNeeded renames an existing avatar file when employeeID changes and returns the updated PhotoURL.
func renameAvatarIfNeeded(oldURL, userID, newEmployeeID string) string {
	if !strings.HasPrefix(oldURL, avatarURLPrefix) {
		return oldURL
	}
	oldFileName := filepath.Base(strings.TrimPrefix(oldURL, avatarURLPrefix))
	newFileName := fmt.Sprintf("%s.jpg", avatarBaseName(userID, newEmployeeID))
	if oldFileName == newFileName {
		return oldURL
	}
	oldPath := filepath.Join(avatarDir, oldFileName)
	newPath := filepath.Join(avatarDir, newFileName)
	if _, err := os.Stat(oldPath); err == nil {
		_ = os.MkdirAll(avatarDir, 0755)
		if err := os.Rename(oldPath, newPath); err == nil {
			return avatarURLPrefix + newFileName
		}
	}
	return oldURL
}
