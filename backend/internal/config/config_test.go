package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"stitch/internal/models"
)

const writerRounds = 50

// TestMain doubles as the writer process of TestUpdateAcrossProcesses.
func TestMain(m *testing.M) {
	path := os.Getenv("STITCH_TEST_CONFIG")
	if path == "" {
		os.Exit(m.Run())
	}
	file = path
	for i := range writerRounds {
		err := Update(func(cfg *models.Config) error {
			cfg.Repos = append(cfg.Repos, models.Repo{Owner: os.Getenv("STITCH_TEST_WRITER"), Name: fmt.Sprint(i)})
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	os.Exit(0)
}

func useTempFile(t *testing.T) {
	t.Helper()
	old := file
	file = filepath.Join(t.TempDir(), "config.json")
	t.Cleanup(func() { file = old })
}

func TestUpdateAcrossProcesses(t *testing.T) {
	useTempFile(t)
	const writers = 4
	done := make(chan error, writers)
	for i := range writers {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "STITCH_TEST_CONFIG="+file, fmt.Sprintf("STITCH_TEST_WRITER=w%d", i))
		go func() {
			out, err := cmd.CombinedOutput()
			if err != nil {
				err = fmt.Errorf("%w: %s", err, out)
			}
			done <- err
		}()
	}
	seen := 0
	for running := writers; running > 0; {
		select {
		case err := <-done:
			running--
			if err != nil {
				t.Error(err)
			}
		default:
			// Readers take no lock, so they must never see a partial file.
			n := len(Read().Repos)
			if n < seen {
				t.Fatalf("read %d repos after %d", n, seen)
			}
			seen = n
		}
	}
	if got := len(Read().Repos); got != writers*writerRounds {
		t.Errorf("lost updates: %d repos, want %d", got, writers*writerRounds)
	}
}

func TestUpdateKeepsUnreadableFile(t *testing.T) {
	useTempFile(t)
	const broken = `{"repos":[{"name":"a"`
	if err := os.WriteFile(file, []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Update(func(cfg *models.Config) error { cfg.FocusProject = "x"; return nil }); err == nil {
		t.Error("Update should fail")
	}
	if data, _ := os.ReadFile(file); string(data) != broken {
		t.Errorf("file was replaced: %s", data)
	}
}
