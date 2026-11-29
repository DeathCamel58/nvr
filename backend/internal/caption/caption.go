// Package caption — текстовые описания событий, посчитанные зрячей моделью.
//
// Зачем. Класс, цвет и вектор приблизительны: «person · red» — это и
// женщина в красном платье, и мужчина в красной куртке. Описание словами
// добавляет то, чего в признаках нет, и по нему работает обычный
// полнотекстовый поиск с русской морфологией.
//
// Почему в фоне и с очередью. Подпись стоит секунды видеокарты, а события
// идут потоком. Считать её в обработчике события нельзя: очередь кадров
// начнёт расти, и детекция отстанет. Поэтому задания копятся в маленькой
// очереди, а при переполнении просто отбрасываются — подпись необязательна,
// детекция важнее.
package caption

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nvr/backend/internal/llm"
	"github.com/rs/zerolog/log"
)

// Config — настройки подписей.
type Config struct {
	// Model — зрячая модель на том же OpenAI-совместимом сервере, что и
	// разбор запросов (например qwen2.5vl:3b).
	Model string
	// QueueSize — сколько заданий ждут обработки. Больше не нужно: при
	// пике событий часть подписей просто не посчитается.
	QueueSize int
}

// Client ставит задания на подпись и пишет результат в базу.
type Client struct {
	llm   *llm.Client
	db    *pgxpool.Pool
	model string
	queue chan job

	// dropped считает отброшенные задания: по нему видно в журнале, что
	// очередь мала, а не что модель молчит.
	dropped atomic.Int64
}

type job struct {
	eventID uuid.UUID
	jpeg    []byte
}

// New собирает клиент подписей. nil llm означает «подписи выключены» —
// вернётся nil, и вызывающий код ничего не делает.
func New(llmClient *llm.Client, db *pgxpool.Pool, cfg Config) *Client {
	if llmClient == nil || db == nil {
		return nil
	}
	if cfg.Model == "" {
		cfg.Model = "qwen2.5vl:3b"
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 64
	}
	client := &Client{
		llm:   llmClient,
		db:    db,
		model: cfg.Model,
		queue: make(chan job, cfg.QueueSize),
	}
	go client.worker()
	log.Info().Str("model", cfg.Model).Int("queue", cfg.QueueSize).
		Msg("подписи событий: зрячая модель")
	return client
}

// Enabled сообщает, включены ли подписи.
func (c *Client) Enabled() bool { return c != nil }

// Submit ставит событие в очередь на подпись.
//
// Неблокирующий: если очередь полна, задание отбрасывается и это видно в
// журнале по счётчику. Ждать здесь нельзя — обработчик события держит
// NATS-сообщение и задерживает остальные.
func (c *Client) Submit(eventID uuid.UUID, jpeg []byte) {
	if c == nil || len(jpeg) == 0 {
		return
	}
	select {
	case c.queue <- job{eventID: eventID, jpeg: jpeg}:
	default:
		if dropped := c.dropped.Add(1); dropped%50 == 1 {
			log.Warn().Int64("dropped", dropped).
				Msg("очередь подписей переполнена — часть событий останется без описания")
		}
	}
}

// worker по очереди описывает кадры и сохраняет результат.
func (c *Client) worker() {
	for item := range c.queue {
		// Отдельный таймаут на одну подпись: модель может быть занята,
		// и одно зависшее задание не должно останавливать очередь.
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		text, err := c.llm.CaptionImage(ctx, item.jpeg, c.model)
		cancel()
		if err != nil {
			// Модель недоступна или вернула ошибку — событие обойдётся
			// без подписи, это не поломка.
			log.Debug().Err(err).Str("event_id", item.eventID.String()[:8]).
				Msg("не удалось посчитать подпись события")
			continue
		}
		c.save(item.eventID, text)
	}
}

// save записывает подпись в базу.
func (c *Client) save(eventID uuid.UUID, text string) {
	if text == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Конфликт игнорируется: повторная доставка события не должна
	// переписывать уже посчитанную подпись.
	if _, err := c.db.Exec(ctx, `
		INSERT INTO event_captions (event_id, text, model)
		VALUES ($1, $2, $3)
		ON CONFLICT (event_id) DO NOTHING
	`, eventID, text, c.model); err != nil {
		log.Warn().Err(err).Str("event_id", eventID.String()[:8]).
			Msg("не удалось сохранить подпись события")
	}
}
