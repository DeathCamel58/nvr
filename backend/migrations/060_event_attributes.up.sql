-- Атрибуты событий для точного поиска по архиву.
--
-- Зачем отдельная таблица. Признаки объекта лежали в metadata (JSONB):
-- цвет, номер, площадь. Выражение metadata->>'color' работает, но индекс
-- по нему строится на точное значение, а добавить новый признак (цвет
-- одежды, тип кузова, пол) означает менять каждый запрос поиска. Здесь
-- признаки — строки одной таблицы: новый признак добавляется вставкой,
-- а поиск не меняется.
--
-- Не JSONB, а плоские пары: по паре (name, value) строится обычный
-- индекс, и фильтр «цвет = красный» не требует разбора JSON на каждой
-- строке.
CREATE TABLE IF NOT EXISTS event_attributes (
    -- Событие, к которому относится признак. Каскад: удалили событие —
    -- ушли и признаки, отдельной чистки не нужно.
    event_id uuid NOT NULL REFERENCES detection_events(id) ON DELETE CASCADE,
    -- Имя признака: color, color_top, color_bottom, plate_text, matched_name.
    -- Набор фиксирован в коде: это часть схемы поиска, а не произвольный
    -- ключ из метаданных детектора.
    name  text NOT NULL,
    -- Значение признака. Для цвета — английское имя (red, black): так же
    -- оно записано в словаре запросов, сравнение остаётся сравнением строк.
    value text NOT NULL,
    -- Уверенность, если источник её даёт. Для цвета — доля площади кадра:
    -- по ней можно отсечь признаки мелких, ненадёжных объектов.
    confidence real,
    -- Кто поставил признак: detector, metadata, operator.
    source text NOT NULL DEFAULT 'detector',
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Один признак одного имени на событие: второе значение перезаписывает
    -- первое, иначе поиск по цвету вернул бы событие дважды.
    PRIMARY KEY (event_id, name)
);

-- Фильтр по имени и значению — основной запрос поиска («цвет = red»).
CREATE INDEX IF NOT EXISTS idx_event_attributes_name_value
    ON event_attributes (name, value);

-- Обратный проход: какие признаки у события (карточка события, отладка).
CREATE INDEX IF NOT EXISTS idx_event_attributes_event
    ON event_attributes (event_id);

COMMENT ON TABLE event_attributes IS
    'Признаки событий (цвет, номер, имя) для точного поиска по архиву';

-- Переносим признаки, которые уже лежат в metadata: без этого поиск по
-- цвету «забыл» бы весь архив, записанный до появления таблицы.
INSERT INTO event_attributes (event_id, name, value, source)
SELECT id, 'color', metadata->>'color', 'metadata'
FROM detection_events
WHERE metadata ? 'color' AND COALESCE(metadata->>'color', '') <> ''
ON CONFLICT (event_id, name) DO NOTHING;

INSERT INTO event_attributes (event_id, name, value, source)
SELECT id, 'plate_text', metadata->>'plate_text', 'metadata'
FROM detection_events
WHERE metadata ? 'plate_text' AND COALESCE(metadata->>'plate_text', '') <> ''
ON CONFLICT (event_id, name) DO NOTHING;

INSERT INTO event_attributes (event_id, name, value, source)
SELECT id, 'matched_name', matched_name, 'metadata'
FROM detection_events
WHERE COALESCE(matched_name, '') <> ''
ON CONFLICT (event_id, name) DO NOTHING;
