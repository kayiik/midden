package commitref

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmdArgs := append([]string{"-C", dir}, args...)
	cmd := exec.Command("git", cmdArgs...)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Skipf("git fixture unavailable: %v: %s", err, raw)
	}
	return strings.TrimSpace(string(raw))
}

func TestCorrelateProvesLocalCommitAndUnverifiedSHA(t *testing.T) {
	dir := t.TempDir()
	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.name", "Synthetic")
	runGit(t, dir, "config", "user.email", "synthetic@example.invalid")
	if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), []byte("synthetic evidence"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "fixture.txt")
	runGit(t, dir, "-c", "user.name=Synthetic", "-c", "user.email=synthetic@example.invalid", "commit", "-m", "Synthetic commit")
	full := runGit(t, dir, "rev-parse", "HEAD")

	refs := Correlate(dir, "kayiik/midden", "The cited change is "+full)
	if len(refs) != 1 || refs[0].Status != "verified" {
		t.Fatalf("local commit was not proved: %+v", refs)
	}
	if !strings.Contains(refs[0].URL, "/commit/"+full) {
		t.Fatalf("commit link missing: %+v", refs)
	}

	refs = Correlate("", "", "An unknown commit 0123456 is mentioned")
	if len(refs) != 1 || refs[0].Status != "unverified" || refs[0].URL != "" {
		t.Fatalf("unverified SHA was not marked: %+v", refs)
	}

	refs = Correlate(dir, "kayiik/midden", strings.Repeat("1700000000 ", 70)+"commit 0123456 and SHA: "+full[:10]+" and "+full[:10])
	if len(refs) != 2 || refs[0].SHA != "0123456" || refs[0].Status != "unverified" || refs[1].SHA != full || refs[1].Status != "verified" {
		t.Fatalf("timestamps crowded out cited commits or duplicate citations: %+v", refs)
	}
}
