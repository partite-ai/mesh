package rest

import (
	"net/http/httptest"
	"testing"
)

func TestNegotiateMediaType(t *testing.T) {
	offers := []string{"text/event-stream", "application/x-ndjson", "application/jsonl", "application/json"}
	tests := []struct {
		name   string
		accept []string
		want   string
		wantOK bool
	}{
		{name: "absent", want: "text/event-stream", wantOK: true},
		{name: "empty", accept: []string{""}, want: "text/event-stream", wantOK: true},
		{name: "any", accept: []string{"*/*"}, want: "text/event-stream", wantOK: true},
		{name: "exact", accept: []string{"application/x-ndjson"}, want: "application/x-ndjson", wantOK: true},
		{name: "exact with params", accept: []string{"application/json; charset=utf-8"}, want: "application/json", wantOK: true},
		{name: "case insensitive", accept: []string{"Application/JSON"}, want: "application/json", wantOK: true},
		{name: "type wildcard", accept: []string{"application/*"}, want: "application/x-ndjson", wantOK: true},
		{name: "exact beats any", accept: []string{"application/json, */*"}, want: "application/json", wantOK: true},
		{name: "q ranks", accept: []string{"text/event-stream;q=0.5, application/jsonl"}, want: "application/jsonl", wantOK: true},
		{name: "q zero excludes", accept: []string{"text/event-stream;q=0, */*"}, want: "application/x-ndjson", wantOK: true},
		{name: "several headers", accept: []string{"text/html", "application/jsonl"}, want: "application/jsonl", wantOK: true},
		{name: "bad range skipped", accept: []string{"nonsense, application/json"}, want: "application/json", wantOK: true},
		{name: "none acceptable", accept: []string{"text/html"}, wantOK: false},
		{name: "all q zero", accept: []string{"*/*;q=0"}, wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			for _, v := range tt.accept {
				r.Header.Add("Accept", v)
			}
			got, ok := negotiateMediaType(r, offers)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("negotiateMediaType(%q) = %q, %v; want %q, %v", tt.accept, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
