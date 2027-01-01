package logs

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestNew_KeepsOrderNumbersAndNoOtherID(t *testing.T) {
	id := strings.Repeat("ab12", 8)
	var buf bytes.Buffer
	slog.New(New(&buf, slog.LevelInfo)).Info("x", "order_id", "ord_"+id, "other", "sess_"+id, "username", "alice")
	if got := buf.String(); !strings.Contains(got, `"order_id":"ord_`+id+`"`) || strings.Contains(got, "sess_"+id) || strings.Contains(got, "alice") {
		t.Errorf("got %s", got)
	}
}
