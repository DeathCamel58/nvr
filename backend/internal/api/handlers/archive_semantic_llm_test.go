package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nvr/backend/internal/llm"
)

// fakeLLM поднимает OpenAI-совместимый сервер с заданным ответом модели.
func fakeLLM(t *testing.T, status int, content string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{
				"message": map[string]string{"content": content},
			}},
		})
	}))
}

func TestParseQueryUsesLLM(t *testing.T) {
	// Модель добавляет класс и цвет там, где словарь их не видит:
	// «женщина» словарю известна, а «в красном платье» — уже нет.
	server := fakeLLM(t, http.StatusOK,
		`{"classes":["person"],"colors":["red"],"keywords":["калитка"]}`)
	defer server.Close()

	handler := &ArchiveSearchHandler{llm: llm.New(llm.Config{
		BaseURL: server.URL,
		Timeout: 2 * time.Second,
	})}

	search, source := handler.parseQuery(context.Background(), "женщина в красном платье у калитки")
	if source != "llm" {
		t.Errorf("источник %q, ожидался llm", source)
	}
	if !equalStrings(search.Classes, []string{"person"}) {
		t.Errorf("classes = %v, ожидалось [person]", search.Classes)
	}
	if !equalStrings(search.Colors, []string{"red"}) {
		t.Errorf("colors = %v, ожидалось [red]", search.Colors)
	}
}

func TestParseQueryFiltersUnknownValues(t *testing.T) {
	// Модель может придумать класс, которого нет в базе: такие значения
	// нельзя пропускать в SQL — фильтр стал бы заведомо пустым.
	server := fakeLLM(t, http.StatusOK,
		`{"classes":["dinosaur","car"],"colors":["ultraviolet","black"],"keywords":[]}`)
	defer server.Close()

	handler := &ArchiveSearchHandler{llm: llm.New(llm.Config{
		BaseURL: server.URL,
		Timeout: 2 * time.Second,
	})}

	search, source := handler.parseQuery(context.Background(), "чёрная машина")
	if source != "llm" {
		t.Errorf("источник %q, ожидался llm", source)
	}
	if !equalStrings(search.Classes, []string{"car"}) {
		t.Errorf("classes = %v, ожидалось [car]", search.Classes)
	}
	if !equalStrings(search.Colors, []string{"black"}) {
		t.Errorf("colors = %v, ожидалось [black]", search.Colors)
	}
}

func TestParseQueryFallsBackToDictionary(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		content string
	}{
		{"модель недоступна", http.StatusInternalServerError, `{}`},
		{"модель ответила мусором", http.StatusOK, "не могу разобрать"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			server := fakeLLM(t, testCase.status, testCase.content)
			defer server.Close()

			handler := &ArchiveSearchHandler{llm: llm.New(llm.Config{
				BaseURL: server.URL,
				Timeout: 2 * time.Second,
			})}

			search, source := handler.parseQuery(context.Background(), "красная машина")
			if source != "dictionary" {
				t.Errorf("источник %q, ожидался dictionary", source)
			}
			// Словарь всё равно разобрал запрос: поиск не должен
			// остаться без фильтров из-за недоступной модели.
			if !equalStrings(search.Classes, []string{"car"}) {
				t.Errorf("classes = %v, ожидалось [car]", search.Classes)
			}
			if !equalStrings(search.Colors, []string{"red"}) {
				t.Errorf("colors = %v, ожидалось [red]", search.Colors)
			}
		})
	}
}

func TestParseQueryWithoutLLM(t *testing.T) {
	// Модель не настроена — работаем словарём и честно сообщаем источник.
	handler := &ArchiveSearchHandler{}
	search, source := handler.parseQuery(context.Background(), "красная машина")
	if source != "dictionary" {
		t.Errorf("источник %q, ожидался dictionary", source)
	}
	if !equalStrings(search.Classes, []string{"car"}) {
		t.Errorf("classes = %v, ожидалось [car]", search.Classes)
	}
}
