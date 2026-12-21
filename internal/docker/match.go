package docker

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// minIDPrefix is the shortest query treated as a container ID prefix, so a
// short word such as "db" is never mistaken for an ID.
const minIDPrefix = 3

// ErrNoMatch is wrapped by the error ResolveContainer returns when nothing
// matches; test for it with errors.Is.
var ErrNoMatch = errors.New("ningún contenedor coincide")

// MatchResult is the outcome of ResolveContainer. Exactly one of the fields
// is set: Match when the query is unambiguous, Candidates (sorted by name,
// two or more) when several containers fit and the caller must decide.
type MatchResult struct {
	Match      *Container
	Candidates []Container
}

// ResolveContainer finds the container the user meant by a partial name.
// Tiers are tried in order and the first with at least one hit wins:
// exact name, ID or ID prefix (query of 3+ chars), exact compose service,
// case-insensitive substring of the name. The exact name comes first so a
// container named "cafe" is never shadowed by another whose ID starts with
// "cafe". Names are compared without the leading "/" the engine sometimes
// adds.
func ResolveContainer(all []Container, query string) (MatchResult, error) {
	if query == "" {
		return MatchResult{}, noMatch(query)
	}
	lower := strings.ToLower(query)

	tiers := []func(Container) bool{
		func(c Container) bool { return trimName(c.Name) == strings.TrimPrefix(query, "/") },
		func(c Container) bool {
			return len(query) >= minIDPrefix && strings.HasPrefix(c.ID, query)
		},
		func(c Container) bool { return c.Service != "" && c.Service == query },
		func(c Container) bool { return strings.Contains(strings.ToLower(trimName(c.Name)), lower) },
	}

	for _, matches := range tiers {
		var hits []Container
		for _, c := range all {
			if matches(c) {
				hits = append(hits, c)
			}
		}
		switch len(hits) {
		case 0:
			continue
		case 1:
			return MatchResult{Match: &hits[0]}, nil
		default:
			sort.Slice(hits, func(i, j int) bool { return trimName(hits[i].Name) < trimName(hits[j].Name) })
			return MatchResult{Candidates: hits}, nil
		}
	}
	return MatchResult{}, noMatch(query)
}

func trimName(name string) string { return strings.TrimPrefix(name, "/") }

func noMatch(query string) error {
	return fmt.Errorf("%w con «%s»", ErrNoMatch, query)
}
