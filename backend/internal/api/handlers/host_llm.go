package handlers

import (
	"net/http"

	"github.com/nvr/backend/internal/hostagent"
)

// Настройки языковой модели из интерфейса.
//
// Значения живут в .env установки, поэтому читает и пишет их агент на
// хосте: у бэкенда нет доступа к файлу. Агент проверяет ключи и формат
// значений по белому списку — произвольную переменную записать нельзя.

// HostLlmState — состояние моделей для страницы «Модели».
type HostLlmState struct {
	// Available — отвечает ли агент.
	Available bool `json:"available"`
	// Values — редактируемые ключи .env (адрес, модели, флаги).
	Values map[string]string `json:"values,omitempty"`
	// Models — что уже скачано в Ollama.
	Models []hostagent.OllamaModel `json:"models"`
	// Job — текущая загрузка модели, если идёт.
	Job *hostagent.OllamaJob `json:"job,omitempty"`
	// Error — почему состояние недоступно (Ollama не запущена и т. п.).
	Error string `json:"error,omitempty"`
}

// HostLlm отдаёт состояние моделей: настройки, список, ход загрузки.
func (h *HostHandler) HostLlm(w http.ResponseWriter, r *http.Request) {
	state := HostLlmState{Models: []hostagent.OllamaModel{}}

	values, err := h.agent.EnvGet(r.Context())
	if err != nil {
		// Агент недоступен — показываем это прямо, без списка моделей.
		writeJSON(w, http.StatusOK, HostLlmState{Available: false, Models: []hostagent.OllamaModel{}, Error: err.Error()})
		return
	}
	state.Available = true
	state.Values = values

	// Список моделей и статус загрузки — дополнительные сведения: если
	// Ollama не запущена, настройки всё равно должны открываться.
	if models, err := h.agent.OllamaModels(r.Context()); err == nil {
		state.Models = models
	} else {
		state.Error = err.Error()
	}
	if job, err := h.agent.OllamaStatus(r.Context()); err == nil {
		state.Job = job
	}

	writeJSON(w, http.StatusOK, state)
}

// HostLlmUpdate записывает настройки моделей в .env.
func (h *HostHandler) HostLlmUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Values map[string]string `json:"values"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "некорректный запрос"})
		return
	}
	if len(req.Values) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "нет значений"})
		return
	}

	restart, err := h.agent.EnvSet(r.Context(), req.Values)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// После записи возвращаем актуальные значения: страница показывает их
	// как есть, а не то, что пришло в запросе.
	values, _ := h.agent.EnvGet(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"values": values,
		// Перезапуск нужен, потому что бэкенд читает .env при старте.
		"restart_required": restart,
	})
}

// HostLlmPull запускает загрузку модели в Ollama.
func (h *HostHandler) HostLlmPull(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string `json:"model"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "некорректный запрос"})
		return
	}
	if req.Model == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "не указана модель"})
		return
	}

	job, err := h.agent.OllamaPull(r.Context(), req.Model)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}
