package provider

// Test for F1/H1 at the transport seam: an envelope whose text is empty
// (whitespace included) is an honest, named transport failure — never a
// successful empty reply.

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

func TestJaiInferenceProviderChatRejectsEmptyReply(t *testing.T) {
	bin := fakeOmlxClient(t, `{"model":"fake-model","text":"   ","usage":{}}`, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	got, err := p.Chat(t.Context(), "sys", []Message{{Role: "user", Text: "hola"}})
	if err == nil {
		t.Fatalf("Chat with an empty reply must fail honestly, got %q and nil error", got)
	}
	if !strings.Contains(err.Error(), "jai_inference") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
	if !strings.Contains(err.Error(), "empty") {
		t.Errorf("error does not name the empty reply:\n%s", err)
	}
	_, err = p.Converse(t.Context(), "sys", []agent.Message{{Role: "user", Text: "hola"}})
	if err == nil {
		t.Fatal("Converse with an empty reply must fail honestly, got nil error")
	}
}
