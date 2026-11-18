package particle

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/partite-ai/mesh/pkg/log"
	prt "github.com/partite-ai/particles/runtime"
)

// loggedRecord is a log line as the JSON handler writes it.
type loggedRecord struct {
	Msg     string `json:"msg"`
	Dropped int    `json:"dropped"`
}

// logged runs forward with a context whose log goes to a buffer, and returns
// the lines written.
func logged(t *testing.T, forward func(ctx context.Context)) []loggedRecord {
	t.Helper()
	var out bytes.Buffer
	ctx := log.WithLogger(context.Background(), slog.New(slog.NewJSONHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug - 8})))
	forward(ctx)
	var records []loggedRecord
	for line := range strings.Lines(out.String()) {
		var r loggedRecord
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatal(err)
		}
		records = append(records, r)
	}
	return records
}

// A call's log lines are forwarded up to the line budget and the byte budget,
// each cut at the message limit; the rest are dropped, and one line says how
// many were.
func TestACallLogForwardsWithinItsBudget(t *testing.T) {
	for _, tc := range []struct {
		name      string
		lines     int
		message   string
		forwarded int
	}{
		{"few lines", 10, "hello", 10},
		{"past the line budget", maxParticleLogLines + 500, "hello", maxParticleLogLines},
		{"past the byte budget", 200, strings.Repeat("x", 4000), maxParticleLogBytes / 4000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			records := logged(t, func(ctx context.Context) {
				callLog := &CallLog{}
				for range tc.lines {
					callLog.Forward(ctx, prt.LogLevelInfo, "console", tc.message)
				}
				callLog.Close(ctx)
			})
			forwarded := 0
			var dropped int
			for _, r := range records {
				if r.Msg == tc.message {
					forwarded++
				} else {
					dropped = r.Dropped
				}
			}
			if forwarded != tc.forwarded || dropped != tc.lines-tc.forwarded {
				t.Errorf("forwarded %d and reported %d dropped; want %d and %d", forwarded, dropped, tc.forwarded, tc.lines-tc.forwarded)
			}
		})
	}

	t.Run("a long message", func(t *testing.T) {
		records := logged(t, func(ctx context.Context) {
			callLog := &CallLog{}
			callLog.Forward(ctx, prt.LogLevelInfo, "console", strings.Repeat("é", maxParticleLogMessageBytes))
			callLog.Close(ctx)
		})
		if len(records) != 1 || !strings.HasSuffix(records[0].Msg, " [cut]") || len(records[0].Msg) > maxParticleLogMessageBytes+len(" [cut]") {
			t.Fatalf("logged %+v, want one line cut at %d bytes", records, maxParticleLogMessageBytes)
		}
	})
}
