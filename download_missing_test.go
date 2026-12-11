package main

import "testing"

// A run that ended with a hole in the middle is not a finished book: the
// missing orders are named so the window can send the person back to them,
// instead of showing 99.97% and exporting a file called "partial".
func TestMissingOrdersNamesTheGap(t *testing.T) {
	// Orders 1..5, with 3 skipped as the site refused it.
	var done []Chapter
	for _, order := range []int{1, 2, 4, 5} {
		done = append(done, Chapter{Order: order, Title: "第" + itoa(order) + "章"})
	}
	catalog := BookCatalog{
		Chapters: sampleRefs(5),
	}

	missing := missingOrders(0, 5, done)
	if len(missing) != 1 || missing[0] != 3 {
		t.Fatalf("missing = %v, want [3]", missing)
	}
	if summary := formatMissing(missing, catalog); summary == "" {
		t.Fatal("the gap has no name for the window")
	}

	// A complete book has no gap, which is what keeps a finished run from
	// reporting a failure.
	var all []Chapter
	for order := 1; order <= 5; order++ {
		all = append(all, Chapter{Order: order})
	}
	if missing := missingOrders(0, 5, all); len(missing) != 0 {
		t.Errorf("a complete book reports missing %v", missing)
	}

	// A resumed run only looks at what it was asked for.
	if missing := missingOrders(3, 5, all); len(missing) != 0 {
		t.Errorf("a resumed run reports missing %v", missing)
	}
}
