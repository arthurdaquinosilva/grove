package recent

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAddAndLoad(t *testing.T) {
	file := filepath.Join(t.TempDir(), "grove", "recent")
	if got := Load(file); got != nil {
		t.Fatalf("missing file: %v", got)
	}
	for _, p := range []string{"/a", "/b", "/a", "relative", "/c\nd", "/c"} {
		if err := Add(file, p); err != nil {
			t.Fatal(err)
		}
	}
	if got := fmt.Sprint(Load(file)); got != "[/c /a /b]" {
		t.Fatalf("list: %s", got)
	}
	for i := 0; i < 30; i++ {
		Add(file, fmt.Sprintf("/r%d", i))
	}
	if got := Load(file); len(got) != Max || got[0] != "/r29" {
		t.Fatalf("kept %d, first %s", len(got), got[0])
	}
	os.WriteFile(file, []byte("junk\n\n/x\n/x\n"), 0o600)
	if got := fmt.Sprint(Load(file)); got != "[/x]" {
		t.Fatalf("junk: %s", got)
	}
}
