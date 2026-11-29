package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FaceEvent — событие с лицом, его вектор и снимок.
//
// Снимок нужен для двух вещей: показать неопознанное лицо оператору и
// досчитать вектор, если событие пришло до появления таблицы event_faces.
type FaceEvent struct {
	EventID      uuid.UUID
	CameraID     uuid.UUID
	Timestamp    time.Time
	SnapshotPath string
	Embedding    []float32
}

// PlateSeen — номер, который встречался в кадре за выбранный период.
type PlateSeen struct {
	Plate    string
	Count    int
	LastSeen time.Time
	CameraID uuid.UUID
	// EventID — самое свежее событие с этим номером: по нему показывается
	// снимок.
	EventID uuid.UUID
}

// FaceAppearance — кадр, в котором модель узнала конкретное лицо.
//
// Отдаётся в ответ на «покажи, где я видел этого человека»: оператору
// нужны время, камера и снимок, поэтому имя камеры берём сразу в запросе.
type FaceAppearance struct {
	EventID      uuid.UUID
	CameraID     uuid.UUID
	CameraName   string
	Timestamp    time.Time
	SnapshotPath string
	Embedding    []float32
	// Score — косинус между вектором эталона и вектором кадра.
	Score float64
}

// FaceEventsWithEmbedding возвращает события с вектором лица за период.
//
// В отличие от UnmatchedFaceEvents под фильтр «без имени» не попадает:
// лицо уже узнано, и вопрос стоит иначе — где ещё оно встречалось.
func (r *RecognitionRepo) FaceEventsWithEmbedding(ctx context.Context,
	since time.Time, limit int) ([]FaceAppearance, error) {
	rows, err := r.db.Query(ctx, `
		SELECT f.event_id, f.camera_id, COALESCE(c.name, ''),
		       f.timestamp, COALESCE(e.snapshot_path, ''), f.embedding
		FROM event_faces f
		JOIN detection_events e ON e.id = f.event_id
		LEFT JOIN cameras c ON c.id = f.camera_id
		WHERE f.timestamp >= $1
		ORDER BY f.timestamp DESC
		LIMIT $2`, since, limit)
	if err != nil {
		return nil, fmt.Errorf("face events with embedding: %w", err)
	}
	defer rows.Close()

	out := make([]FaceAppearance, 0)
	for rows.Next() {
		var item FaceAppearance
		if err := rows.Scan(&item.EventID, &item.CameraID, &item.CameraName,
			&item.Timestamp, &item.SnapshotPath, &item.Embedding); err != nil {
			return nil, fmt.Errorf("scan face appearance: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// KnownFaceEmbedding возвращает вектор эталонного снимка из справочника.
//
// Пустой вектор означает «биометрия не рассчитана»: снимок загрузили, а
// модель по нему не проходила — такое лицо в распознавании не участвует.
func (r *RecognitionRepo) KnownFaceEmbedding(ctx context.Context,
	id uuid.UUID) ([]float32, error) {
	var embedding []float32
	err := r.db.QueryRow(ctx,
		`SELECT embedding FROM known_faces WHERE id = $1`, id).Scan(&embedding)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("known face embedding: %w", err)
	}
	return embedding, nil
}

// FaceEventsMissingEmbedding возвращает события с лицами, у которых нет
// сохранённого вектора.
//
// Такие события появились до миграции `063` (вектор раньше не хранился)
// или пришли от детектора без пробы. Вектор для них досчитывается из
// снимка и кэшируется — второй раз модель уже не дёргаем.
func (r *RecognitionRepo) FaceEventsMissingEmbedding(ctx context.Context,
	since time.Time, limit int) ([]FaceEvent, error) {
	rows, err := r.db.Query(ctx, `
		SELECT e.id, e.camera_id, e.timestamp, COALESCE(e.snapshot_path, '')
		FROM detection_events e
		LEFT JOIN event_faces f ON f.event_id = e.id
		WHERE e.object_class = 'face'
		  AND e.timestamp >= $1
		  AND f.event_id IS NULL
		  AND e.snapshot_path IS NOT NULL
		ORDER BY e.timestamp DESC
		LIMIT $2`, since, limit)
	if err != nil {
		return nil, fmt.Errorf("face events missing embedding: %w", err)
	}
	defer rows.Close()

	out := make([]FaceEvent, 0)
	for rows.Next() {
		var item FaceEvent
		if err := rows.Scan(&item.EventID, &item.CameraID, &item.Timestamp,
			&item.SnapshotPath); err != nil {
			return nil, fmt.Errorf("scan face event: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SaveFaceEmbedding сохраняет вектор лица для события.
func (r *RecognitionRepo) SaveFaceEmbedding(ctx context.Context, eventID, cameraID uuid.UUID,
	timestamp time.Time, embedding []float32) error {
	if _, err := r.db.Exec(ctx, `
		INSERT INTO event_faces (event_id, camera_id, timestamp, embedding)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (event_id) DO NOTHING
	`, eventID, cameraID, timestamp, embedding); err != nil {
		return fmt.Errorf("save face embedding: %w", err)
	}
	return nil
}

// UnmatchedFaceEvents возвращает лица, которые не сопоставлены со
// справочником: именно их оператор видит как «неопознанные».
func (r *RecognitionRepo) UnmatchedFaceEvents(ctx context.Context, since time.Time,
	limit int) ([]FaceEvent, error) {
	rows, err := r.db.Query(ctx, `
		SELECT f.event_id, f.camera_id, f.timestamp,
		       COALESCE(e.snapshot_path, ''), f.embedding
		FROM event_faces f
		JOIN detection_events e ON e.id = f.event_id
		WHERE e.matched_id IS NULL
		  AND f.timestamp >= $1
		ORDER BY f.timestamp DESC
		LIMIT $2`, since, limit)
	if err != nil {
		return nil, fmt.Errorf("unmatched face events: %w", err)
	}
	defer rows.Close()

	out := make([]FaceEvent, 0)
	for rows.Next() {
		var item FaceEvent
		if err := rows.Scan(&item.EventID, &item.CameraID, &item.Timestamp,
			&item.SnapshotPath, &item.Embedding); err != nil {
			return nil, fmt.Errorf("scan unmatched face: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// FaceEventByID возвращает лицо события вместе с путём снимка.
func (r *RecognitionRepo) FaceEventByID(ctx context.Context, eventID uuid.UUID) (*FaceEvent, error) {
	var item FaceEvent
	err := r.db.QueryRow(ctx, `
		SELECT f.event_id, f.camera_id, f.timestamp,
		       COALESCE(e.snapshot_path, ''), f.embedding
		FROM event_faces f
		JOIN detection_events e ON e.id = f.event_id
		WHERE f.event_id = $1`, eventID).
		Scan(&item.EventID, &item.CameraID, &item.Timestamp, &item.SnapshotPath,
			&item.Embedding)
	if err != nil {
		return nil, fmt.Errorf("face event: %w", err)
	}
	return &item, nil
}

// SnapshotPathByEventID возвращает путь снимка события — нужен, когда у
// события ещё нет вектора, а назвать лицо уже можно.
func (r *RecognitionRepo) SnapshotPathByEventID(ctx context.Context, eventID uuid.UUID) (string, error) {
	var path string
	err := r.db.QueryRow(ctx, `
		SELECT COALESCE(snapshot_path, '') FROM detection_events WHERE id = $1`, eventID).
		Scan(&path)
	if err != nil {
		return "", fmt.Errorf("snapshot path: %w", err)
	}
	return path, nil
}

// SetEventsMatched проставляет результат сопоставления событиям.
//
// Одним запросом по списку: при названии лица под обновление попадают
// десятки событий, и отдельный UPDATE на каждое — лишние обращения.
func (r *RecognitionRepo) SetEventsMatched(ctx context.Context, ids []uuid.UUID,
	matchID uuid.UUID, name, matchType string) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	tag, err := r.db.Exec(ctx, `
		UPDATE detection_events
		SET matched_id = $2, matched_name = $3, match_type = $4
		WHERE id = ANY($1)`, ids, matchID, name, matchType)
	if err != nil {
		return 0, fmt.Errorf("set events matched: %w", err)
	}
	return tag.RowsAffected(), nil
}

// SeenPlates возвращает номера, которые распознавались в кадре за период.
//
// Данные берутся из событий, а не из справочника: справочник отвечает на
// вопрос «кто свои», а здесь нужен ответ «что вообще проезжало» — из этого
// списка оператор и выбирает, кого назвать.
func (r *RecognitionRepo) SeenPlates(ctx context.Context, since time.Time,
	limit int) ([]PlateSeen, error) {
	rows, err := r.db.Query(ctx, `
		SELECT COALESCE(metadata->>'plate_text', '') AS plate,
		       count(*)::int,
		       max(timestamp) AS last_seen,
		       (array_agg(camera_id ORDER BY timestamp DESC))[1] AS camera_id,
		       (array_agg(id ORDER BY timestamp DESC))[1] AS event_id
		FROM detection_events
		WHERE object_class = 'plate'
		  AND timestamp >= $1
		  AND COALESCE(metadata->>'plate_text', '') <> ''
		GROUP BY 1
		ORDER BY last_seen DESC
		LIMIT $2`, since, limit)
	if err != nil {
		return nil, fmt.Errorf("seen plates: %w", err)
	}
	defer rows.Close()

	out := make([]PlateSeen, 0)
	for rows.Next() {
		var item PlateSeen
		if err := rows.Scan(&item.Plate, &item.Count, &item.LastSeen,
			&item.CameraID, &item.EventID); err != nil {
			return nil, fmt.Errorf("scan seen plate: %w", err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// BackfillPlateEvents проставляет имя владельца событиям с этим номером.
//
// Задним числом: номер распознавался и раньше, но имени у него не было.
// Сравнение по тексту номера — он нормализован детектором при записи.
func (r *RecognitionRepo) BackfillPlateEvents(ctx context.Context, plate string,
	matchID uuid.UUID, name string) (int64, error) {
	tag, err := r.db.Exec(ctx, `
		UPDATE detection_events
		SET matched_id = $2, matched_name = $3, match_type = 'known'
		WHERE object_class = 'plate'
		  AND COALESCE(metadata->>'plate_text', '') = $1`, plate, matchID, name)
	if err != nil {
		return 0, fmt.Errorf("backfill plate events: %w", err)
	}
	return tag.RowsAffected(), nil
}
