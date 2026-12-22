package operation

import "testing"

// TestConflictDomainHierarchicalMatching pins the pure judgement from
// docs/lessons/operations.md §3: dot-boundary ancestor matching (the "16
// line pure function + 8 cases" the lesson says is reusable as-is).
func TestConflictDomainHierarchicalMatching(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"a.b", "a.b.c", true},                     // ancestor
		{"a.b.c", "a.b", true},                     // descendant, symmetric
		{"a", "a.b", true},                         // single-segment ancestor
		{"a.b", "a.b", true},                       // equality intersects
		{"a.c", "a.b", false},                      // siblings under the same parent
		{"a", "ab", false},                         // prefix must land on a dot boundary
		{"", "a", false},                           // the empty name is not a scope
		{"pool1.vols", "pool1.vols.backups", true}, // realistic nesting
	}
	for _, c := range cases {
		if got := domainIntersects(c.a, c.b); got != c.want {
			t.Errorf("domainIntersects(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
		if got := domainIntersects(c.b, c.a); got != c.want {
			t.Errorf("domainIntersects(%q, %q) = %v, want %v (must be symmetric)", c.b, c.a, got, c.want)
		}
	}
}

func TestDomainsIntersectSets(t *testing.T) {
	if !domainsIntersect([]string{"tank", "pool2"}, []string{"pool2.vol1"}) {
		t.Error("list intersection must match the intersecting pair pool2 ~ pool2.vol1")
	}
	if domainsIntersect([]string{"tank"}, []string{"pool2"}) {
		t.Error("disjoint lists must not intersect")
	}
	if domainsIntersect(nil, []string{"tank"}) {
		t.Error("an empty domain list must intersect nothing (target fence alone applies)")
	}
	if domainsIntersect(nil, nil) {
		t.Error("two empty lists must not intersect")
	}
}
