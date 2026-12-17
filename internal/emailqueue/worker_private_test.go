package emailqueue

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"strings"
	"testing"

	"studsphere/backend/internal/shared/config"
	"studsphere/backend/internal/shared/logger"

	"github.com/hibiken/asynq"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func TestPrivatePayloadKeepsRecipientOutOfLogsAndErrors(t *testing.T) {
	oldCfg, oldLog := config.AppConfig, logger.Log
	t.Cleanup(func() { config.AppConfig, logger.Log = oldCfg, oldLog; log.SetOutput(os.Stderr) })
	// Nothing listens on port 1, so the send fails and exercises the error path too.
	config.AppConfig = &config.Config{SMTPHost: "127.0.0.1", SMTPPort: "1"}
	core, logs := observer.New(zap.DebugLevel)
	logger.Log = zap.New(core).Sugar()
	var std bytes.Buffer
	log.SetOutput(&std)

	raw, err := json.Marshal(Payload{To: "friend@private.test", Subject: "Asha invited you", HTML: "<html></html>", Private: true})
	if err != nil {
		t.Fatal(err)
	}
	taskErr := handleGenericTask(context.Background(), asynq.NewTask(TypeSendGenericHTML, raw))
	if taskErr == nil {
		t.Fatal("expected the send to fail")
	}
	all := std.String() + taskErr.Error()
	for _, entry := range logs.All() {
		b, _ := json.Marshal(entry.ContextMap())
		all += entry.Message + string(b)
		for _, f := range entry.Context {
			if e, ok := f.Interface.(error); ok {
				all += e.Error()
			}
		}
	}
	if logs.Len() == 0 {
		t.Fatal("failure was not logged")
	}
	if strings.Contains(all, "friend@private.test") {
		t.Fatalf("recipient leaked: %s", all)
	}
}
