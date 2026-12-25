// Package standin is a stand-in for a chat gateway: a local server that
// answers POST /v1/chat/completions the way one in front of a chat product
// does, limits and all, without any model behind it. Tests and the design
// lab use it; what it "writes" comes from the caller or from Sketch, which
// draws fair designs at random.
//
// The behavior copied is the documented one: only model, messages, stream
// and the ignored token limits are accepted, content is text only, every
// answer ends with a reference line, a busy provider is a 429, a refusal a
// 400 and a prompt that may have been delivered a 424.
package standin

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"doodlequest/internal/recipe"
)

// Reply is what the stand-in does with one request.
type Reply struct {
	Text string
	// Status and Code make it an error instead; RetryAfter is in seconds.
	Status, RetryAfter int
	Code               string
}

// Server is the stand-in. Answer is called for every request that is well
// formed, with the text of its messages.
type Server struct {
	Answer func(system, user string) Reply

	mu    sync.Mutex
	busy  bool
	calls int
}

// Calls is how many requests reached Answer.
func (s *Server) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
		fail(w, http.StatusNotFound, "not_found", "no such endpoint", 0)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		fail(w, http.StatusRequestEntityTooLarge, "request_too_large", "request body exceeds the 1 MiB limit", 0)
		return
	}
	var body map[string]json.RawMessage
	if json.Unmarshal(raw, &body) != nil {
		fail(w, http.StatusBadRequest, "invalid_json", "invalid request", 0)
		return
	}
	for field := range body {
		switch field {
		case "model", "messages", "stream", "max_tokens", "max_completion_tokens", "user":
		default:
			fail(w, http.StatusBadRequest, "unsupported_parameter", "unsupported request parameter(s): "+field, 0)
			return
		}
	}
	var messages []struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(body["messages"], &messages) != nil || len(messages) == 0 {
		fail(w, http.StatusBadRequest, "invalid_messages", "messages are needed", 0)
		return
	}
	var system, user strings.Builder
	for i, m := range messages {
		var content string
		if json.Unmarshal(m.Content, &content) != nil {
			var parts []struct{ Type, Text string }
			if json.Unmarshal(m.Content, &parts) != nil {
				fail(w, http.StatusBadRequest, "invalid_content", "content must be text", 0)
				return
			}
			for j, p := range parts {
				if p.Type != "text" {
					fail(w, http.StatusBadRequest, "unsupported_content", fmt.Sprintf("messages[%d].content[%d] is not text", i, j), 0)
					return
				}
				content += p.Text + "\n"
			}
		}
		if m.Role == "system" {
			system.WriteString(content + "\n")
		} else {
			user.WriteString(content + "\n")
		}
	}
	// One slot for each provider.
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		fail(w, http.StatusTooManyRequests, "provider_busy", "all eligible providers are busy", 1)
		return
	}
	s.busy = true
	s.calls++
	call := s.calls
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.busy = false; s.mu.Unlock() }()

	reply := s.Answer(system.String(), user.String())
	ref := fmt.Sprintf("standin-s%08x-r%08x", 0x6761c3a2, call)
	if reply.Status != 0 && reply.Status != http.StatusOK {
		fail(w, reply.Status, reply.Code, "the stand-in was told to fail [ref "+ref+"]", reply.RetryAfter)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Gateway-Provider", "standin")
	w.Header().Set("X-Gateway-Model", "standin/none")
	in, out := (system.Len()+user.Len())/4, len(reply.Text)/4
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id": "chatcmpl-standin", "object": "chat.completion", "created": 0, "model": "auto",
		"choices": []any{map[string]any{"index": 0, "finish_reason": "stop",
			"message": map[string]any{"role": "assistant", "content": reply.Text + "\n\n`" + ref + "`"}}},
		"usage":             map[string]any{"prompt_tokens": in, "completion_tokens": out, "total_tokens": in + out},
		"x_usage_estimated": true,
	})
}

func fail(w http.ResponseWriter, status int, code, message string, retry int) {
	if retry > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": message, "type": "invalid_request_error", "code": code}})
}

var (
	wantWide  = regexp.MustCompile(`strings of exactly (\d) characters`)
	wantCount = regexp.MustCompile(`with exactly (\d) designs`)
	wantRows  = regexp.MustCompile(`draw about (\d+) rows in all`)
	wantGoal  = regexp.MustCompile(`never use o or O`)
	wantSafe  = regexp.MustCompile(`never use x`)
	wantRoute = regexp.MustCompile(`no place twice in a row, from: ([a-z, ]+)\.`)
)

// Sketch answers a design prompt with designs drawn at random within its
// rules, and says nothing about the story. It is the floor a real model has
// to beat: what is gained with it comes from drawing levels at all and from
// keeping the best of several, not from any idea in them.
func Sketch(seed int64) func(system, user string) Reply {
	rng := rand.New(rand.NewSource(seed))
	number := func(re *regexp.Regexp, s string, otherwise int) int {
		if m := re.FindStringSubmatch(s); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
		return otherwise
	}
	return func(system, _ string) Reply {
		cols := number(wantWide, system, 0)
		var designs []map[string]any
		for i := 0; i < number(wantCount, system, 1); i++ {
			d := map[string]any{"twist": fmt.Sprintf("random sketch %d", i+1)}
			if cols > 0 {
				d["acts"] = sketchActs(rng, cols, number(wantRows, system, 24), !wantGoal.MatchString(system), !wantSafe.MatchString(system))
			}
			if m := wantRoute.FindStringSubmatch(system); m != nil {
				places := strings.Split(m[1], ", ")
				rng.Shuffle(len(places), func(a, b int) { places[a], places[b] = places[b], places[a] })
				d["trail"] = places[:min(len(places), 3+rng.Intn(3))]
			}
			designs = append(designs, d)
		}
		raw, _ := json.Marshal(map[string]any{"designs": designs})
		return Reply{Text: "```json\n" + string(raw) + "\n```"}
	}
}

func sketchActs(rng *rand.Rand, cols, rows int, goodies, hazards bool) []recipe.Act {
	speeds := [][]string{{"gentle", "steady", "quick"}, {"steady", "quick", "rush"}, {"gentle", "quick", "steady", "rush"}}[rng.Intn(3)]
	var acts []recipe.Act
	for k, speed := range speeds {
		a := recipe.Act{Speed: speed}
		empty := k == 0 && !goodies
		for j := 0; j < min(max(rows/len(speeds), recipe.MinActRows), recipe.MaxActRows); j++ {
			row := []byte(strings.Repeat(".", cols))
			if goodies && (empty || rng.Float64() < 0.75) {
				row[rng.Intn(cols)] = "oooO"[rng.Intn(4)]
			}
			if hazards && (k > 0 || j > 1 || j > 0 && !goodies) && (empty || rng.Float64() < 0.35+0.15*float64(k)) {
				row[rng.Intn(cols)] = 'x'
			}
			empty = strings.Trim(string(row), ".") == ""
			a.Rows = append(a.Rows, string(row))
		}
		acts = append(acts, a)
	}
	return acts
}
