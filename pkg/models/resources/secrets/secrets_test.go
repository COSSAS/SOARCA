package secrets

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const testSecret = "hunter2"

type step struct {
	name  string
	value Value
}

func TestValueNeverPrints(t *testing.T) {
	value := NewValue([]byte(testSecret))
	nested := step{name: "login", value: value}

	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%d", "%x", "%q"} {
		for _, subject := range []any{value, nested, &nested} {
			out := fmt.Sprintf(verb, subject)
			if strings.Contains(out, testSecret) || strings.Contains(out, fmt.Sprintf("%x", testSecret)) {
				t.Errorf("%s of %T leaked: %s", verb, subject, out)
			}
		}
	}

	out, _ := json.Marshal(Secret{Metadata: Metadata{Name: "db"}, Value: value})
	if strings.Contains(string(out), testSecret) {
		t.Errorf("json leaked: %s", out)
	}
}

func TestValueCopies(t *testing.T) {
	input := []byte(testSecret)
	value := NewValue(input)
	input[0] = 'X'
	value.Reveal()[1] = 'Y'
	if string(value.Reveal()) != testSecret {
		t.Fatalf("value changed: %s", value.Reveal())
	}
}
