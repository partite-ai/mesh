package externaltool

import (
	"strings"
	"testing"
)

func TestAToolListIsCheckedAgainstEachLimit(t *testing.T) {
	var unnamed, longName, large ToolListCheck
	if unnamed.Add("", 0) == nil {
		t.Error("a tool with no name was accepted")
	}
	if longName.Add(strings.Repeat("a", MaxToolNameLength+1), 0) == nil {
		t.Error("a name over the limit was accepted")
	}
	if large.Add("t", MaxToolBytes+1) == nil {
		t.Error("a tool over the limit was accepted")
	}

	var many ToolListCheck
	for i := range MaxTools {
		if err := many.Add("t", 1); err != nil {
			t.Fatalf("tool %d: %v", i+1, err)
		}
	}
	if many.Add("t", 1) == nil {
		t.Error("a tool over the count was accepted")
	}

	var heavy ToolListCheck
	for i := range MaxToolListBytes / MaxToolBytes {
		if err := heavy.Add("t", MaxToolBytes); err != nil {
			t.Fatalf("tool %d: %v", i+1, err)
		}
	}
	if heavy.Add("t", 1) == nil {
		t.Error("a list over the size was accepted")
	}
}
