package docker

import (
	"errors"
	"strings"
	"testing"
)

func names(cs []Container) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Name)
	}
	return out
}

func TestResolve_ExactNameBeatsSubstring(t *testing.T) {
	all := []Container{{ID: "aaa111", Name: "api-worker"}, {ID: "bbb222", Name: "api"}}
	res, err := ResolveContainer(all, "api")
	if err != nil || res.Match == nil || res.Match.Name != "api" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

// A container literally named "cafe" must win over another container whose
// ID happens to start with "cafe".
func TestResolve_ExactNameBeatsIDPrefix(t *testing.T) {
	all := []Container{{ID: "cafe0123456789", Name: "web"}, {ID: "bbb222", Name: "cafe"}}
	res, err := ResolveContainer(all, "cafe")
	if err != nil || res.Match == nil || res.Match.Name != "cafe" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestResolve_LeadingSlashIgnored(t *testing.T) {
	res, err := ResolveContainer([]Container{{ID: "aaa111", Name: "/api"}}, "api")
	if err != nil || res.Match == nil {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestResolve_ServiceName(t *testing.T) {
	all := []Container{
		{ID: "aaa111", Name: "nexus_soft-api-1", Service: "api"},
		{ID: "bbb222", Name: "nexus_soft-db-1", Service: "db"},
	}
	res, err := ResolveContainer(all, "api")
	if err != nil || res.Match == nil || res.Match.Name != "nexus_soft-api-1" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestResolve_Ambiguous(t *testing.T) {
	all := []Container{
		{ID: "bbb222", Name: "portfolio-api-1", Service: "api"},
		{ID: "aaa111", Name: "nexus_soft-api-1", Service: "api"},
	}
	res, err := ResolveContainer(all, "api")
	if err != nil || res.Match != nil || len(res.Candidates) != 2 {
		t.Fatalf("got %+v, %v", res, err)
	}
	if got := names(res.Candidates); got[0] != "nexus_soft-api-1" || got[1] != "portfolio-api-1" {
		t.Fatalf("candidates not sorted by name: %v", got)
	}
}

func TestResolve_SubstringCaseInsensitive(t *testing.T) {
	res, err := ResolveContainer([]Container{{ID: "aaa111", Name: "My-Postgres-1"}}, "postg")
	if err != nil || res.Match == nil {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestResolve_IDPrefix(t *testing.T) {
	all := []Container{{ID: "abc123def", Name: "one"}, {ID: "fff999", Name: "two"}}
	res, err := ResolveContainer(all, "abc")
	if err != nil || res.Match == nil || res.Match.Name != "one" {
		t.Fatalf("got %+v, %v", res, err)
	}
}

func TestResolve_ShortIDPrefixIgnored(t *testing.T) {
	// "ab" is too short to be an ID prefix and is not in any name.
	_, err := ResolveContainer([]Container{{ID: "abc123", Name: "one"}}, "ab")
	if !errors.Is(err, ErrNoMatch) {
		t.Fatalf("got %v", err)
	}
}

func TestResolve_NoMatch(t *testing.T) {
	_, err := ResolveContainer([]Container{{ID: "abc123", Name: "one"}}, "zzz")
	if !errors.Is(err, ErrNoMatch) || !strings.Contains(err.Error(), "«zzz»") {
		t.Fatalf("got %v", err)
	}
}

func TestResolve_EmptyQuery(t *testing.T) {
	_, err := ResolveContainer([]Container{{ID: "abc123", Name: "one"}}, "")
	if !errors.Is(err, ErrNoMatch) {
		t.Fatalf("got %v", err)
	}
}
