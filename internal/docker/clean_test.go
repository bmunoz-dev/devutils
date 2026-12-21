package docker_test

import (
	"context"
	"strings"
	"testing"

	"github.com/bmunoz-dev/devutils/internal/docker"
	"github.com/bmunoz-dev/devutils/internal/docker/dockertest"
)

// cleanFake has one of each kind of candidate, plus things that must be kept.
func cleanFake() *dockertest.Fake {
	return &dockertest.Fake{
		Containers: []docker.Container{
			{ID: "c1", Name: "old", State: docker.StateExited},
			{ID: "c2", Name: "live", State: docker.StateRunning},
		},
		Images: []docker.Image{
			{ID: "i1", Size: 100, Dangling: true},
			{ID: "i2", Tags: []string{"app:1"}, Size: 200},
			{ID: "i3", Tags: []string{"db:1"}, Size: 300, Containers: 1},
			{ID: "i4", Size: 50, Dangling: true, Containers: 1},
		},
		Volumes: []docker.Volume{
			{Name: "anon1", Anonymous: true, Size: 10},
			{Name: "pgdata", Size: 1000},
			{Name: "inuse", Size: 500, InUse: true},
		},
		Disk: docker.DiskUsage{BuildCacheSize: 400},
	}
}

func cats(p docker.CleanPlan) []docker.CleanCategory { return p.Categories }

func names(p docker.CleanPlan, c docker.CleanCategory) []string {
	var out []string
	for _, it := range p.Items {
		if it.Category == c {
			out = append(out, it.ID)
		}
	}
	return out
}

func TestBuildCleanPlan_DefaultIsSafe(t *testing.T) {
	p, err := docker.BuildCleanPlan(context.Background(), cleanFake(), docker.CleanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := []docker.CleanCategory{"containers", "dangling_images", "networks", "build_cache"}
	if got := cats(p); strings.Join(toS(got), ",") != strings.Join(toS(want), ",") {
		t.Fatalf("categories = %v, want %v", got, want)
	}
	for _, it := range p.Items {
		if strings.HasSuffix(string(it.Category), "volumes") || it.ID == "i2" {
			t.Errorf("unexpected item in default plan: %+v", it)
		}
	}
	if got := names(p, "dangling_images"); len(got) != 1 || got[0] != "i1" {
		t.Errorf("dangling = %v, want [i1] (i4 is used by a container)", got)
	}
	if got := names(p, "containers"); len(got) != 1 || got[0] != "c1" {
		t.Errorf("containers = %v, want [c1]", got)
	}
	if p.TotalSize != 500 {
		t.Errorf("TotalSize = %d, want 500", p.TotalSize)
	}
}

func toS(c []docker.CleanCategory) []string {
	var s []string
	for _, x := range c {
		s = append(s, string(x))
	}
	return s
}

func TestBuildCleanPlan_ImagesReplacesDangling(t *testing.T) {
	p, err := docker.BuildCleanPlan(context.Background(), cleanFake(), docker.CleanOptions{Images: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(p, "dangling_images"); len(got) != 0 {
		t.Errorf("dangling_images should be replaced, got %v", got)
	}
	if got := names(p, "unused_images"); len(got) != 2 {
		t.Errorf("unused_images = %v, want i1 and i2", got)
	}
}

func TestBuildCleanPlan_NegativeSizeCountsAsZero(t *testing.T) {
	f := cleanFake()
	f.Images[0].Size = -1
	p, _ := docker.BuildCleanPlan(context.Background(), f, docker.CleanOptions{})
	if p.TotalSize != 400 {
		t.Errorf("TotalSize = %d, want 400", p.TotalSize)
	}
}

func TestBuildCleanPlan_NamedVolumesExcluded(t *testing.T) {
	p, err := docker.BuildCleanPlan(context.Background(), cleanFake(), docker.CleanOptions{Volumes: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(p, "anonymous_volumes"); len(got) != 1 || got[0] != "anon1" {
		t.Errorf("anonymous = %v", got)
	}
	if got := names(p, "named_volumes"); len(got) != 0 {
		t.Errorf("named volumes must be excluded, got %v", got)
	}
}

func TestBuildCleanPlan_SelectedNamedVolume(t *testing.T) {
	p, err := docker.BuildCleanPlan(context.Background(), cleanFake(), docker.CleanOptions{SelectedVolumes: []string{"pgdata"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(p, "named_volumes"); len(got) != 1 || got[0] != "pgdata" {
		t.Errorf("named = %v, want [pgdata]", got)
	}
	if got := names(p, "anonymous_volumes"); len(got) != 0 {
		t.Errorf("anonymous should not be included, got %v", got)
	}
}

func TestBuildCleanPlan_SelectedErrors(t *testing.T) {
	_, err := docker.BuildCleanPlan(context.Background(), cleanFake(), docker.CleanOptions{SelectedVolumes: []string{"nope"}})
	if err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("missing volume error = %v", err)
	}
	_, err = docker.BuildCleanPlan(context.Background(), cleanFake(), docker.CleanOptions{SelectedVolumes: []string{"inuse"}})
	if err == nil || !strings.Contains(err.Error(), "inuse") || !strings.Contains(err.Error(), "en uso") {
		t.Errorf("in-use volume error = %v", err)
	}
}

func TestBuildCleanPlan_InUseNeverIncluded(t *testing.T) {
	p, err := docker.BuildCleanPlan(context.Background(), cleanFake(), docker.CleanOptions{Volumes: true, NamedVolumes: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range p.Items {
		if it.ID == "inuse" {
			t.Fatalf("in-use volume in plan: %+v", it)
		}
	}
	if got := names(p, "named_volumes"); len(got) != 1 || got[0] != "pgdata" {
		t.Errorf("named = %v", got)
	}
}

func TestBuildCleanPlan_BuildCacheZeroKeepsCategory(t *testing.T) {
	f := cleanFake()
	f.Disk.BuildCacheSize = 0
	p, _ := docker.BuildCleanPlan(context.Background(), f, docker.CleanOptions{})
	if got := names(p, "build_cache"); len(got) != 0 {
		t.Errorf("no build cache item expected, got %v", got)
	}
	found := false
	for _, c := range p.Categories {
		found = found || c == "build_cache"
	}
	if !found {
		t.Error("build_cache category should stay listed")
	}
}

func TestExecuteCleanPlan_NamedViaRemove(t *testing.T) {
	f := cleanFake()
	f.Reclaimed = 7
	p, err := docker.BuildCleanPlan(context.Background(), f, docker.CleanOptions{SelectedVolumes: []string{"pgdata"}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := docker.ExecuteCleanPlan(context.Background(), f, p)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(f.Calls, "|")
	if !strings.Contains(joined, "RemoveVolume pgdata") || strings.Contains(joined, "PruneVolumes") {
		t.Errorf("calls = %v", f.Calls)
	}
	// Order: containers → images → networks → build cache → volumes.
	want := []string{"PruneContainers", "PruneImages all=false", "PruneNetworks", "PruneBuildCache", "RemoveVolume pgdata"}
	if strings.Join(f.Calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %v, want %v", f.Calls, want)
	}
	if got != 7*3+1000 {
		t.Errorf("reclaimed = %d, want %d", got, 7*3+1000)
	}
}

func TestExecuteCleanPlan_SkipsUnselectedAndContinuesOnError(t *testing.T) {
	f := cleanFake()
	f.Errs = map[string]error{"PruneContainers": context_err("boom")}
	p, _ := docker.BuildCleanPlan(context.Background(), f, docker.CleanOptions{Images: true})
	_, err := docker.ExecuteCleanPlan(context.Background(), f, p)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(strings.Join(f.Calls, "|"), "PruneImages all=true") {
		t.Errorf("later steps must still run: %v", f.Calls)
	}
}

type context_err string

func (e context_err) Error() string { return string(e) }

func TestCategoryLabel(t *testing.T) {
	if got := docker.CategoryLabel(docker.CleanNamedVolumes); got != "Volúmenes con nombre" {
		t.Errorf("label = %q", got)
	}
	if got := docker.CategoryLabel("otra"); got != "otra" {
		t.Errorf("unknown category should pass through, got %q", got)
	}
}
