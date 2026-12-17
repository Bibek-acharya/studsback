package emailqueue

import (
	"bufio"
	"mime"
	"net"
	"net/mail"
	"strings"
	"testing"

	"studsphere/backend/internal/shared/config"
	"studsphere/backend/internal/shared/logger"

	"go.uber.org/zap"
)

// captureMessage runs deliver against a one-shot local SMTP server and returns
// the DATA it received.
func captureMessage(t *testing.T, subject string) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			close(got)
			return
		}
		defer conn.Close()
		r := bufio.NewReader(conn)
		var data strings.Builder
		inData := false
		conn.Write([]byte("220 test\r\n"))
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				close(got)
				return
			}
			switch {
			case inData && line == ".\r\n":
				inData = false
				got <- data.String()
				conn.Write([]byte("250 ok\r\n"))
			case inData:
				data.WriteString(line)
			case strings.HasPrefix(line, "DATA"):
				inData = true
				conn.Write([]byte("354 go\r\n"))
			case strings.HasPrefix(line, "QUIT"):
				conn.Write([]byte("221 bye\r\n"))
				return
			default:
				conn.Write([]byte("250 ok\r\n"))
			}
		}
	}()
	oldCfg, oldLog := config.AppConfig, logger.Log
	t.Cleanup(func() { config.AppConfig, logger.Log = oldCfg, oldLog })
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	config.AppConfig = &config.Config{SMTPHost: "127.0.0.1", SMTPPort: port}
	logger.Log = zap.NewNop().Sugar()
	if err := deliver("friend@private.test", subject, "<html></html>", true); err != nil {
		t.Fatal(err)
	}
	return <-got
}

func TestSubjectIsRFC2047Encoded(t *testing.T) {
	for _, subject := range []string{"Asha invited you to StudSphere", "आशा invited you to StudSphere"} {
		msg, err := mail.ReadMessage(strings.NewReader(captureMessage(t, subject)))
		if err != nil {
			t.Fatal(err)
		}
		raw := msg.Header.Get("Subject")
		for i := 0; i < len(raw); i++ {
			if raw[i] >= 0x80 {
				t.Fatalf("raw 8-bit subject header %q", raw)
			}
		}
		decoded, err := new(mime.WordDecoder).DecodeHeader(raw)
		if err != nil || decoded != subject {
			t.Fatalf("subject %q decoded to %q (%v)", raw, decoded, err)
		}
		if subject[0] == 'A' && raw != subject {
			t.Fatalf("ASCII subject changed: %q", raw)
		}
	}
}
