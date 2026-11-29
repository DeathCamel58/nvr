// Package hostagent — клиент агента управления хостом.
//
// Настройки времени и сети меняются на самом хосте, а бэкенд работает
// в контейнере. Вместо того чтобы давать контейнеру полные права,
// системные изменения выполняет отдельная служба на хосте: она слушает
// локальный сокет и знает только нужные операции.
//
// Пакет реализует клиентскую половину: собрать запрос, отправить его
// в сокет и разобрать ответ.
package hostagent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

// DefaultSocketPath — путь к сокету внутри контейнера.
//
// Каталог монтируется из хоста, поэтому путь должен совпадать с тем,
// что задан в настройках службы агента.
const DefaultSocketPath = "/run/nvr-agent/agent.sock"

// Таймауты. Смена настроек сети долго ждёт подтверждения связи, поэтому
// на это действие лимит отдельный и заметно больше.
const (
	requestTimeout = 30 * time.Second
	// networkTimeout учитывает проверку связи после применения: агент
	// ждёт восстановления сети до минуты.
	networkTimeout = 150 * time.Second
	// updateTimeout — проверка обновлений: агент забирает изменения из
	// репозитория в интернете, и на медленном канале это долго.
	updateTimeout = 200 * time.Second
	// certificateTimeout — выпуск сертификата: агент скачивает образ acme.sh,
	// ходит к Let's Encrypt и обновляет DNS-запись. Первый запуск с загрузкой
	// образа занимает больше минуты, и обрывать его нельзя: сертификат может
	// остаться выпущенным, а служба — нет.
	certificateTimeout = 240 * time.Second
	// detectionRestartTimeout — перезапуск контейнеров видеоаналитики.
	// Обычно это несколько секунд, но остановка детектора ждёт завершения
	// текущего кадра, а запуск — освобождения памяти видеокарты прежним
	// контейнером. Минуты на это не уходит, но и 30 секунд мало.
	detectionRestartTimeout = 180 * time.Second
)

// Client обращается к агенту через локальный сокет.
type Client struct {
	path string
}

// New собирает клиент для указанного сокета.
func New(path string) *Client {
	if strings.TrimSpace(path) == "" {
		path = DefaultSocketPath
	}
	return &Client{path: path}
}

// request — то, что отправляется агенту.
type request struct {
	Action  string         `json:"action"`
	Payload map[string]any `json:"payload,omitempty"`
}

// response — ответ агента.
//
// Разбираем в общий вид: набор полей отличается от действия к действию,
// а вызывающему коду нужен и признак успеха, и понятная ошибка.
type response struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
}

// call отправляет действие и возвращает сырой ответ.
func (c *Client) call(ctx context.Context, action string, payload map[string]any) (map[string]any, error) {
	// Диал-таймаут к сокету короткий: если агент не запущен, ждать
	// нечего — соединение либо есть, либо нет.
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "unix", c.path)
	if err != nil {
		// Самая частая причина — служба агента не установлена или
		// остановлена. Говорим об этом прямо, а не отдаём «no such file».
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, errors.New("агент управления хостом не ответил")
		}
		if pe, ok := err.(*net.OpError); ok && pe.Op == "dial" {
			return nil, errors.New("агент управления хостом недоступен — проверьте службу nvr-agent на сервере")
		}
		return nil, fmt.Errorf("не удалось подключиться к агенту: %w", err)
	}
	defer conn.Close()

	deadline := time.Now().Add(requestTimeout)
	switch action {
	case "network_apply":
		deadline = time.Now().Add(networkTimeout)
	case "update_check":
		// Проверка обновлений обращается к репозиторию в интернете:
		// это единственное действие, которое может длиться минутами.
		deadline = time.Now().Add(updateTimeout)
	case "turn_cert_issue":
		// Выпуск сертификата ходит в Let's Encrypt и может скачивать образ
		// acme.sh, поэтому лимит здесь свой.
		deadline = time.Now().Add(certificateTimeout)
	case "detection_restart":
		// Перезапуск контейнеров детекции: агент останавливает и поднимает
		// их, а это дольше обычного запроса.
		deadline = time.Now().Add(detectionRestartTimeout)
	}
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	_ = conn.SetDeadline(deadline)

	body, err := json.Marshal(request{Action: action, Payload: payload})
	if err != nil {
		return nil, err
	}
	body = append(body, '\n')

	if _, err := conn.Write(body); err != nil {
		return nil, fmt.Errorf("не удалось отправить запрос агенту: %w", err)
	}

	// Ответ — одна строка JSON. Читаем через сканер с увеличенным буфером:
	// статус времени отдаёт довольно длинный текст chrony.
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return nil, fmt.Errorf("не удалось прочитать ответ агента: %w", err)
		}
		return nil, errors.New("агент закрыл соединение без ответа")
	}

	var raw map[string]any
	if err := json.Unmarshal(scanner.Bytes(), &raw); err != nil {
		return nil, fmt.Errorf("некорректный ответ агента: %w", err)
	}

	var resp response
	if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		if resp.Error == "" {
			resp.Error = "агент вернул ошибку без описания"
		}
		return raw, errors.New(resp.Error)
	}

	return raw, nil
}

// Available проверяет, отвечает ли агент.
//
// Нужен для интерфейса: если служба не установлена, страница настроек
// показывает это понятным текстом, а не ошибкой на каждом действии.
func (c *Client) Available(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	_, err := c.call(ctx, "ping", nil)
	return err == nil
}

// TimeState — состояние времени на сервере.
type TimeState struct {
	// Timezone — часовой пояс системы, например Europe/Moscow.
	Timezone string `json:"timezone"`
	// NTPEnabled — работает ли синхронизация времени.
	NTPEnabled bool `json:"ntp_enabled"`
	// Synchronized — подтверждена ли синхронизация.
	Synchronized bool `json:"synchronized"`
	// Servers — серверы времени из настроек.
	Servers []string `json:"servers"`
	// ServerMode — отдаём ли время камерам.
	ServerMode bool `json:"server_mode"`
	// Service — какая служба синхронизации работает.
	Service string `json:"service"`
	// LocalTime — текущее время сервера.
	LocalTime string `json:"local_time"`
	// Tracking — подробности от chrony (только в режиме сервера).
	Tracking string `json:"tracking,omitempty"`
}

// TimeState запрашивает состояние времени.
func (c *Client) TimeState(ctx context.Context) (*TimeState, error) {
	raw, err := c.call(ctx, "time_state", nil)
	if err != nil {
		return nil, err
	}

	st := &TimeState{}
	marshal, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(marshal, st); err != nil {
		return nil, fmt.Errorf("не удалось разобрать состояние времени: %w", err)
	}
	return st, nil
}

// SetTimezone меняет часовой пояс системы.
func (c *Client) SetTimezone(ctx context.Context, timezone string) error {
	_, err := c.call(ctx, "time_set_timezone", map[string]any{"timezone": timezone})
	return err
}

// SetNTPServers задаёт список серверов времени.
func (c *Client) SetNTPServers(ctx context.Context, servers []string) error {
	_, err := c.call(ctx, "time_set_servers", map[string]any{"servers": servers})
	return err
}

// SetServerMode включает или выключает режим сервера времени для камер.
func (c *Client) SetServerMode(ctx context.Context, enabled bool) error {
	_, err := c.call(ctx, "time_set_server_mode", map[string]any{"enabled": enabled})
	return err
}

// ComposeJob — состояние сборки или запуска контейнеров.
//
// Сборка образов занимает минуты, поэтому агент запускает её в фоне и
// сразу отвечает, а ход работы отдаёт отдельным действием. Здесь те же
// поля, что в ответе агента: страница моделей показывает их как есть.
type ComposeJob struct {
	// State: idle, running, done, error.
	State      string   `json:"state"`
	Action     string   `json:"action"`
	Services   []string `json:"services"`
	Step       string   `json:"step"`
	StartedAt  string   `json:"started_at"`
	FinishedAt string   `json:"finished_at"`
	Error      string   `json:"error"`
	// Output — последние строки вывода compose: по ним видно, где
	// остановилась сборка, без доступа к журналу службы на хосте.
	Output string `json:"output"`
}

// ComposeContainer — контейнер стека.
type ComposeContainer struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Status  string `json:"status"`
	Image   string `json:"image"`
}

// composeStart запускает действие compose, которое агент выполняет в фоне.
func (c *Client) composeStart(ctx context.Context, action, key string, payload map[string]any) (*ComposeJob, error) {
	raw, err := c.call(ctx, action, payload)
	if err != nil {
		return nil, err
	}
	job := &ComposeJob{}
	if err := decodeRaw(raw, job); err != nil {
		return nil, err
	}
	// Агент отвечает на запуск полями верхнего уровня, а не объектом job:
	// так ответ короче, и состояние всё равно читается отдельно.
	if job.State == "" {
		job.State = stringValue(raw["state"])
	}
	if job.Action == "" {
		job.Action = key
	}
	return job, nil
}

// ComposeBuild пересобирает образы указанных сервисов.
func (c *Client) ComposeBuild(ctx context.Context, services []string) (*ComposeJob, error) {
	return c.composeStart(ctx, "compose_build", "build", map[string]any{"services": services})
}

// ComposeUp поднимает контейнеры указанных сервисов.
func (c *Client) ComposeUp(ctx context.Context, services, profiles []string) (*ComposeJob, error) {
	return c.composeStart(ctx, "compose_up", "up", map[string]any{
		"services": services, "profiles": profiles,
	})
}

// ComposePull скачивает свежие образы указанных сервисов.
func (c *Client) ComposePull(ctx context.Context, services []string) (*ComposeJob, error) {
	return c.composeStart(ctx, "compose_pull", "pull", map[string]any{"services": services})
}

// ComposeStatus возвращает состояние текущей сборки или запуска.
func (c *Client) ComposeStatus(ctx context.Context) (*ComposeJob, error) {
	raw, err := c.call(ctx, "compose_status", nil)
	if err != nil {
		return nil, err
	}
	job := &ComposeJob{}
	// Состояние приходит вложенным в job: на запуске — поля верхнего
	// уровня, при чтении — объект. Разбираем оба вида одним способом.
	if inner, ok := raw["job"]; ok {
		if err := decodeRawValue(inner, job); err != nil {
			return nil, err
		}
		return job, nil
	}
	if err := decodeRaw(raw, job); err != nil {
		return nil, err
	}
	return job, nil
}

// ComposeContainers возвращает список контейнеров стека.
func (c *Client) ComposeContainers(ctx context.Context) ([]ComposeContainer, error) {
	raw, err := c.call(ctx, "compose_ps", nil)
	if err != nil {
		return nil, err
	}
	items, ok := raw["containers"].([]any)
	if !ok {
		// Пустой список и отсутствие поля означают одно и то же: сервисов
		// нет. Ошибкой это не считаем — стек мог быть остановлен целиком.
		return []ComposeContainer{}, nil
	}
	containers := make([]ComposeContainer, 0, len(items))
	for _, item := range items {
		var container ComposeContainer
		if err := decodeRawValue(item, &container); err != nil {
			continue
		}
		containers = append(containers, container)
	}
	return containers, nil
}

// EnvGet возвращает значения редактируемых ключей .env.
//
// Секретов среди них нет: адрес модели, её имя, флаги. Пароли базы и
// токены в белый список агента не входят.
func (c *Client) EnvGet(ctx context.Context) (map[string]string, error) {
	raw, err := c.call(ctx, "env_get", nil)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	if err := decodeRawValue(raw["values"], &values); err != nil {
		return nil, err
	}
	return values, nil
}

// EnvSet записывает значения в .env.
//
// Возвращает признак «нужен перезапуск»: бэкенд читает эти переменные при
// старте, и без перезапуска контейнера они не подействуют.
func (c *Client) EnvSet(ctx context.Context, values map[string]string) (bool, error) {
	raw, err := c.call(ctx, "env_set", map[string]any{"values": values})
	if err != nil {
		return false, err
	}
	restart, _ := raw["restart_required"].(bool)
	return restart, nil
}

// OllamaModel — модель, установленная в Ollama.
type OllamaModel struct {
	Name     string `json:"name"`
	Size     string `json:"size"`
	Modified string `json:"modified"`
}

// OllamaJob — состояние загрузки модели.
type OllamaJob struct {
	State      string `json:"state"`
	Model      string `json:"model"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	Error      string `json:"error"`
}

// OllamaModels возвращает список моделей Ollama.
func (c *Client) OllamaModels(ctx context.Context) ([]OllamaModel, error) {
	raw, err := c.call(ctx, "ollama_models", nil)
	if err != nil {
		return nil, err
	}
	items, ok := raw["models"].([]any)
	if !ok {
		return []OllamaModel{}, nil
	}
	models := make([]OllamaModel, 0, len(items))
	for _, item := range items {
		var model OllamaModel
		if err := decodeRawValue(item, &model); err != nil {
			continue
		}
		models = append(models, model)
	}
	return models, nil
}

// OllamaPull запускает загрузку модели в фоне.
func (c *Client) OllamaPull(ctx context.Context, model string) (*OllamaJob, error) {
	raw, err := c.call(ctx, "ollama_pull", map[string]any{"model": model})
	if err != nil {
		return nil, err
	}
	job := &OllamaJob{}
	if err := decodeRaw(raw, job); err != nil {
		return nil, err
	}
	return job, nil
}

// OllamaStatus возвращает состояние загрузки модели.
func (c *Client) OllamaStatus(ctx context.Context) (*OllamaJob, error) {
	raw, err := c.call(ctx, "ollama_status", nil)
	if err != nil {
		return nil, err
	}
	job := &OllamaJob{}
	if err := decodeRawValue(raw["job"], job); err != nil {
		return nil, err
	}
	return job, nil
}

// decodeRaw разбирает ответ агента в структуру.
func decodeRaw(raw map[string]any, target any) error {
	return decodeRawValue(raw, target)
}

// decodeRawValue разбирает значение любого вида (объект ответа или элемент
// списка) в структуру через JSON: так не нужно вручную приводить типы.
func decodeRawValue(value any, target any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("не удалось разобрать ответ агента: %w", err)
	}
	return nil
}

// stringValue достаёт строку из необязательного поля ответа.
func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

// Address — адрес интерфейса с маской.
type Address struct {
	Address string `json:"address"`
	Prefix  int    `json:"prefix"`
}

// Interface — сетевой интерфейс сервера.
type Interface struct {
	Name      string    `json:"name"`
	MAC       string    `json:"mac"`
	State     string    `json:"state"`
	Addresses []Address `json:"addresses"`
	Gateway   string    `json:"gateway"`
}

// NetworkConfig — настройки сети из конфигурации.
type NetworkConfig struct {
	// Mode: dhcp или static.
	Mode      string    `json:"mode"`
	Interface string    `json:"interface"`
	Addresses []Address `json:"addresses"`
	Gateway   string    `json:"gateway"`
	DNS       []string  `json:"dns"`
	// File — файл, из которого прочитаны настройки.
	File string `json:"file"`
}

// NetworkState — состояние сети: настройки и живые интерфейсы.
type NetworkState struct {
	Config     NetworkConfig `json:"config"`
	Interfaces []Interface   `json:"interfaces"`
}

// NetworkState запрашивает состояние сети.
func (c *Client) NetworkState(ctx context.Context) (*NetworkState, error) {
	raw, err := c.call(ctx, "network_state", nil)
	if err != nil {
		return nil, err
	}

	st := &NetworkState{}
	marshal, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(marshal, st); err != nil {
		return nil, fmt.Errorf("не удалось разобрать состояние сети: %w", err)
	}
	return st, nil
}

// ApplyNetworkRequest — запрос на смену настроек сети.
type ApplyNetworkRequest struct {
	Interface string   `json:"interface"`
	Mode      string   `json:"mode"` // dhcp или static
	Address   string   `json:"address,omitempty"`
	Prefix    int      `json:"prefix,omitempty"`
	Gateway   string   `json:"gateway,omitempty"`
	DNS       []string `json:"dns,omitempty"`
}

// ApplyNetwork применяет настройки сети.
//
// Долгая операция: агент ждёт восстановления связи и при неудаче сам
// возвращает прежний конфиг. Ошибка здесь означает именно откат.
func (c *Client) ApplyNetwork(ctx context.Context, req ApplyNetworkRequest) error {
	payload := map[string]any{
		"interface": req.Interface,
		"mode":      req.Mode,
	}
	if req.Address != "" {
		payload["address"] = req.Address
		payload["prefix"] = req.Prefix
	}
	if req.Gateway != "" {
		payload["gateway"] = req.Gateway
	}
	if len(req.DNS) > 0 {
		payload["dns"] = req.DNS
	}

	_, err := c.call(ctx, "network_apply", payload)
	return err
}

// GPU — состояние одной видеокарты.
//
// Числовые поля указатели: nvidia-smi отдаёт «N/A» там, где датчика нет,
// и это нужно отличать от нуля. Ноль загрузки — карта простаивает,
// отсутствие данных — она вообще не сообщает о себе.
type GPU struct {
	Index         int      `json:"index"`
	Name          string   `json:"name"`
	Temperature   *float64 `json:"temperature"`
	Utilization   *float64 `json:"utilization"`
	MemoryUsedMB  *float64 `json:"memory_used_mb"`
	MemoryTotalMB *float64 `json:"memory_total_mb"`
}

// Temperature — показание температурного датчика.
type Temperature struct {
	Label   string  `json:"label"`
	Celsius float64 `json:"celsius"`
}

// HardwareState — состояние железа, которое видно только с хоста.
//
// В контейнере этих данных нет: видеокарта не пробрасывается, а
// температурные датчики в sysfs виртуальной машины пусты.
type HardwareState struct {
	GPUs         []GPU         `json:"gpus"`
	Temperatures []Temperature `json:"temperatures"`
	// CPUTemp — температура процессора. Может отсутствовать: на
	// виртуальных машинах датчиков обычно нет.
	CPUTemp *float64 `json:"cpu_temp"`
}

// HardwareState запрашивает состояние железа у службы на хосте.
func (c *Client) HardwareState(ctx context.Context) (*HardwareState, error) {
	raw, err := c.call(ctx, "hardware_state", nil)
	if err != nil {
		return nil, err
	}

	st := &HardwareState{}
	marshal, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(marshal, st); err != nil {
		return nil, fmt.Errorf("не удалось разобрать состояние железа: %w", err)
	}
	return st, nil
}
