package mailer

import (
	"strings"
	"testing"
)

func TestMessageIDUsesSenderDomain(t *testing.T) {
	id := messageID("LibreChair <no-reply@librechair.org>")
	if !strings.HasSuffix(id, "@librechair.org") || len(id) < 32+len("@librechair.org") {
		t.Fatalf("unexpected message id %q", id)
	}
	if messageID("no-reply@librechair.org") == id {
		t.Fatal("message ids must be unique")
	}
	if !strings.HasSuffix(messageID("garbage"), "@localhost.localdomain") {
		t.Fatal("fallback domain not used")
	}
}
