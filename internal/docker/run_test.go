package docker

import (
	"slices"
	"testing"
)

func TestRunArgs(t *testing.T) {
	if got, want := RunArgs("nginx", RunOptions{}), []string{"run", "-d", "nginx"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got := RunArgs("postgres:17", RunOptions{
		Name: "db", Ports: []string{"5433:5432"}, Env: []string{"A=1,2", "B"},
		Volumes: []string{"data:/data"}, Remove: true, Command: []string{"sh", "-c", "ls -l"},
	})
	want := []string{"run", "-d", "--name", "db", "-p", "5433:5432", "-e", "A=1,2", "-e", "B",
		"-v", "data:/data", "--rm", "postgres:17", "sh", "-c", "ls -l"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
