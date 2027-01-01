package main

import (
	"fmt"
	"testing"
)

// A bon's habit must not change between runs, and every list must end in what
// settles it, unless the buyer never does.
func TestHabit(t *testing.T) {
	seen := map[int]int{}
	for i := range 2000 {
		id := fmt.Sprintf("bon-%d", i)
		plan := habit(id)
		if fmt.Sprint(plan) != fmt.Sprint(habit(id)) {
			t.Fatalf("%s: habit changes", id)
		}
		for n, p := range plan {
			if last := n == len(plan)-1; (!last || p.open) && (p.part <= 0 || p.part >= 1) {
				t.Fatalf("%s: part %d pays %v", id, n, p.part)
			}
			if n > 0 && p.days <= plan[n-1].days {
				t.Fatalf("%s: parts out of order %v", id, plan)
			}
		}
		seen[len(plan)]++
	}
	if seen[1] == 0 || seen[2] == 0 {
		t.Fatalf("habits %v", seen)
	}
}
