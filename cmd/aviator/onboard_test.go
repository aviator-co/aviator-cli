package main

import (
	"context"
	"strings"
	"testing"
)

func TestOnboardNeedsARole(t *testing.T) {
	onboardCmd.SetContext(context.Background())
	for _, args := range [][]string{nil, {"admin"}} {
		err := onboardCmd.RunE(onboardCmd, args)
		if err == nil || !strings.Contains(err.Error(), "aviator onboard reviewer") {
			t.Errorf("%v: err = %v, want one naming the walkthroughs", args, err)
		}
	}
}

func TestPrintOnboardPutsTheFactsAndRequestBeforeTheWalkthrough(t *testing.T) {
	var b strings.Builder
	facts := []string{"Aviator: signed in to https://api.aviator.co.", "Preview docs: none in .aviator/verify/skills/."}
	if err := printOnboard(&b, "author", facts, "start from #12", "# Your first Verify review\n"); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	order := []string{"author onboarding walkthrough", "- Aviator: signed in", "- Preview docs", "The user's request: start from #12", "# Your first Verify review"}
	last := -1
	for _, want := range order {
		i := strings.Index(got, want)
		if i <= last {
			t.Fatalf("%q missing or out of order in:\n%s", want, got)
		}
		last = i
	}
}

func TestPrintOnboardLeavesOutAnEmptyRequest(t *testing.T) {
	var b strings.Builder
	if err := printOnboard(&b, "reviewer", nil, "", "body"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "request") {
		t.Errorf("output mentions a request:\n%s", b.String())
	}
}
