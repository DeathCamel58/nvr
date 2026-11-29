package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// testServer поднимает OpenAI-совместимый сервер, который отвечает
// заданной строкой в поле content.
func testServer(t *testing.T, status int, content string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("путь %q, ожидался /chat/completions", r.URL.Path)
		}
		var req chatRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("не удалось разобрать запрос: %v", err)
		}
		if req.Temperature != 0 {
			t.Errorf("temperature = %v, ожидался 0", req.Temperature)
		}
		w.WriteHeader(status)
		reply := map[string]any{
			"choices": []map[string]any{{
				"message": map[string]string{"content": content},
			}},
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
}

func TestParseQuery(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    Parsed
	}{
		{
			name:    "чистый JSON",
			content: `{"classes":["person"],"colors":["red"],"keywords":["калитка"]}`,
			want:    Parsed{Classes: []string{"person"}, Colors: []string{"red"}, Keywords: []string{"калитка"}},
		},
		{
			// Модели часто оборачивают ответ в markdown — это не ошибка.
			name:    "JSON в markdown",
			content: "```json\n{\"classes\":[\"car\"],\"colors\":[\"black\"],\"keywords\":[]}\n```",
			want:    Parsed{Classes: []string{"car"}, Colors: []string{"black"}, Keywords: []string{}},
		},
		{
			name:    "пояснение до и после",
			content: `Разбор: {"classes":[],"colors":["blue"],"keywords":[]} — готово`,
			want:    Parsed{Classes: []string{}, Colors: []string{"blue"}, Keywords: []string{}},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := testServer(t, http.StatusOK, testCase.content)
			defer server.Close()

			client := New(Config{BaseURL: server.URL, Model: "test", Timeout: 2 * time.Second})
			parsed, err := client.ParseQuery(context.Background(), "женщина в красном платье")
			if err != nil {
				t.Fatalf("ошибка: %v", err)
			}
			if !equal(parsed.Classes, testCase.want.Classes) {
				t.Errorf("classes = %v, ожидалось %v", parsed.Classes, testCase.want.Classes)
			}
			if !equal(parsed.Colors, testCase.want.Colors) {
				t.Errorf("colors = %v, ожидалось %v", parsed.Colors, testCase.want.Colors)
			}
			if !equal(parsed.Keywords, testCase.want.Keywords) {
				t.Errorf("keywords = %v, ожидалось %v", parsed.Keywords, testCase.want.Keywords)
			}
		})
	}
}

func TestParseQueryErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		content string
	}{
		{"сервер вернул ошибку", http.StatusInternalServerError, `{}`},
		{"ответ без JSON", http.StatusOK, "не могу разобрать запрос"},
		{"битый JSON", http.StatusOK, `{"classes": [}`},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := testServer(t, testCase.status, testCase.content)
			defer server.Close()

			client := New(Config{BaseURL: server.URL, Timeout: 2 * time.Second})
			if _, err := client.ParseQuery(context.Background(), "машина"); err == nil {
				t.Fatal("ожидалась ошибка, получен успех")
			}
		})
	}
}

func TestNewDisabled(t *testing.T) {
	// Пустой адрес — модели нет: вызывающий код обязан это увидеть и
	// работать по словарю.
	if client := New(Config{}); client != nil {
		t.Fatal("ожидался nil при пустом BaseURL")
	}
	var disabled *Client
	if disabled.Enabled() {
		t.Fatal("nil-клиент не должен считаться включённым")
	}
}

func equal(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}
