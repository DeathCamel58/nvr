package handlers

import (
	"net/http"

	"github.com/nvr/backend/internal/hostagent"
)

// Управление сервисами стека из интерфейса.
//
// Работает через агента на хосте: docker есть только там, а бэкенд в
// контейнере намеренно без системных прав. Агент проверяет имена сервисов
// и профилей по белому списку, поэтому передать произвольную команду
// compose отсюда нельзя.

// composeRequest — тело запроса на сборку, запуск или загрузку образов.
type composeRequest struct {
	// Services — имена сервисов compose; пусто означает «все».
	Services []string `json:"services"`
	// Profiles — профили compose (detection, minio, sip, tls). Без них
	// сервисы под профилем не поднимутся, поэтому передаются явно.
	Profiles []string `json:"profiles"`
}

// ComposeContainers отдаёт список контейнеров стека.
func (h *HostHandler) ComposeContainers(w http.ResponseWriter, r *http.Request) {
	containers, err := h.agent.ComposeContainers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available":  true,
		"containers": containers,
	})
}

// ComposeStatus отдаёт состояние текущей сборки или запуска.
func (h *HostHandler) ComposeStatus(w http.ResponseWriter, r *http.Request) {
	job, err := h.agent.ComposeStatus(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "job": job})
}

// ComposeBuild запускает пересборку образов в фоне.
func (h *HostHandler) ComposeBuild(w http.ResponseWriter, r *http.Request) {
	h.startCompose(w, r, func(req composeRequest) (*hostagent.ComposeJob, error) {
		return h.agent.ComposeBuild(r.Context(), req.Services)
	})
}

// ComposeUp запускает контейнеры в фоне.
func (h *HostHandler) ComposeUp(w http.ResponseWriter, r *http.Request) {
	h.startCompose(w, r, func(req composeRequest) (*hostagent.ComposeJob, error) {
		return h.agent.ComposeUp(r.Context(), req.Services, req.Profiles)
	})
}

// ComposePull скачивает образы в фоне.
func (h *HostHandler) ComposePull(w http.ResponseWriter, r *http.Request) {
	h.startCompose(w, r, func(req composeRequest) (*hostagent.ComposeJob, error) {
		return h.agent.ComposePull(r.Context(), req.Services)
	})
}

// startCompose разбирает тело запроса и запускает действие агента.
//
// Ошибка агента возвращается как 400: она почти всегда означает
// недопустимое имя сервиса или профиля, а не сбой сервера.
func (h *HostHandler) startCompose(w http.ResponseWriter, r *http.Request,
	start func(composeRequest) (*hostagent.ComposeJob, error)) {
	var req composeRequest
	// Тело может быть пустым: это законный запрос «собери/подними всё».
	if r.ContentLength > 0 {
		if err := decodeJSONBody(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "некорректный запрос"})
			return
		}
	}

	job, err := start(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}
