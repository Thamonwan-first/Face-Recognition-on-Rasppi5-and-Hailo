package postgres

import "testing"

func TestNewPostgresDBRequiresDatabaseURL(t *testing.T) {
	db, err := NewPostgresDB("")
	if err == nil {
		if db != nil {
			_ = db.Close()
		}
		t.Fatal("expected an error when the database URL is empty")
	}
	if db != nil {
		_ = db.Close()
		t.Fatal("expected no database handle when the database URL is empty")
	}
}
