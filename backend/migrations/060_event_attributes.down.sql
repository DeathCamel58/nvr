-- Откат таблицы признаков.
--
-- Данные не восстанавливаем: исходные значения остаются в
-- detection_events.metadata, и повторная миграция заполнит таблицу заново.
DROP TABLE IF EXISTS event_attributes;
