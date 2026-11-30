package mailer

import (
	"errors"
	"testing"
)

func TestSMTPErrorPassesThroughOthers(t *testing.T) {
	if smtpError(nil) != nil {
		t.Fatal("nil")
	}
	e := errors.New("dial tcp: refused")
	if smtpError(e) != e {
		t.Fatal("non-SMTP errors must pass through")
	}
}
