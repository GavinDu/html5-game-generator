package designer

import (
	"strings"
	"testing"

	"doodlequest/internal/pipeline"
	"doodlequest/internal/store"
)

func TestInstall(t *testing.T) {
	for _, c := range []struct {
		name, want, wrong string
		env               map[string]string
	}{
		{"nothing set", "designer: off", "", nil},
		{"another provider", "designer: off", "", map[string]string{"DQ_LLM_PROVIDER": "anthropic"}},
		{"gateway without an address", "", "DQ_LLM_BASE_URL", map[string]string{"DQ_LLM_PROVIDER": "gateway"}},
		{"gateway", "3 designs a request, up to 1 request(s)", "", map[string]string{"DQ_LLM_PROVIDER": "Gateway", "DQ_LLM_BASE_URL": "http://127.0.0.1:8080/v1"}},
		{"the name openai", "3 designs a request", "", map[string]string{"DQ_LLM_PROVIDER": "openai", "DQ_LLM_BASE_URL": "http://127.0.0.1:17080/v1", "DQ_LLM_RESPONSE_FORMAT": "none"}},
		{"words only", "names and words only", "", map[string]string{"DQ_LLM_PROVIDER": "openai-compatible", "DQ_LLM_BASE_URL": "https://models.example/v1", "DQ_LLM_DESIGNS": "0"}},
		{"too many designs", "", "DQ_LLM_DESIGNS", map[string]string{"DQ_LLM_DESIGNS": "40"}},
		{"a lab that cannot run", "", "DQ_PLAY_LAB is on", map[string]string{"DQ_PLAY_LAB": "on", "DQ_PLAY_LAB_NODE": "no-such-node"}},
		{"a wrong switch", "", "must be on or off", map[string]string{"DQ_PLAY_LAB": "yes"}},
	} {
		said, err := Install(pipeline.NewRunner(store.NewMemoryStore()), func(k string) string { return c.env[k] })
		if c.wrong != "" {
			if err == nil || !strings.Contains(err.Error(), c.wrong) {
				t.Errorf("%s: %q, %v", c.name, said, err)
			}
		} else if err != nil || !strings.Contains(said, c.want) {
			t.Errorf("%s: %q, %v", c.name, said, err)
		}
	}
}
