package logfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOneFileADayAndOldOnesGo(t *testing.T) {
	dir := t.TempDir()
	other := filepath.Join(dir, "notes.log")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	w := New(dir, 2*24*time.Hour)
	now := time.Date(2027, 3, 1, 23, 0, 0, 0, time.Local)
	w.now = func() time.Time { return now }
	for range 6 {
		if _, err := w.Write([]byte("line\n")); err != nil {
			t.Fatal(err)
		}
		now = now.AddDate(0, 0, 1)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	list, _ := filepath.Glob(filepath.Join(dir, "app-*.log"))
	if len(list) != 3 || filepath.Base(list[2]) != "app-2027-03-06.log" {
		t.Errorf("kept %v", list)
	}
	if _, err := os.Stat(other); err != nil {
		t.Error("only its own files may go")
	}
}
