// Package vector — хранение и сравнение векторов событий.
//
// Векторы лежат в базе дважды: в колонке bytea (float32 little-endian) и,
// если установлено расширение pgvector, в колонке vec с HNSW-индексом.
// Косинус по индексу считает сама база: на окне в несколько дней перебор
// десятков тысяч векторов в памяти приложения заметен, а окно шире суток
// на нём вообще не открыть. Двоичная колонка остаётся ради совместимости
// со старыми установками и для пересчёта архива без pgvector.
package vector

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
)

// Encode упаковывает вектор в двоичный вид для хранения.
func Encode(vec []float32) []byte {
	out := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
	return out
}

// Decode разбирает вектор из двоичного вида.
//
// Битые данные не считаются ошибкой выше по стеку: такой вектор просто
// пропускается, а поиск работает по остальным. Иначе одна испорченная
// строка ломала бы весь поиск по архиву.
func Decode(raw []byte) []float32 {
	if len(raw) < 4 || len(raw)%4 != 0 {
		return nil
	}
	out := make([]float32, len(raw)/4)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(raw[i*4:]))
	}
	return out
}

// Format переводит вектор в текстовый вид pgvector: «[0.1,0.2,0.3]».
//
// Это штатный вход для параметра запроса вида $1::vector: pgvector сам
// разберёт строку в своё представление. Двоичный формат сюда не годится —
// он перепутал бы порядок байт с внутренним layout типа vector.
func Format(vec []float32) string {
	if len(vec) == 0 {
		return "[]"
	}
	var b strings.Builder
	b.Grow(len(vec) * 12)
	b.WriteByte('[')
	for i, v := range vec {
		if i > 0 {
			b.WriteByte(',')
		}
		// strconv.FormatFloat с -1 отдаёт кратчайшее представление,
		// которое читается обратно без потери точности.
		b.WriteString(strconv.FormatFloat(float64(v), 'f', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

// Cosine считает косинусное сходство двух векторов.
//
// Векторы из модели уже нормированы, но норму всё равно считаем: если
// раздача изменится (другая модель, обрезка), сравнение останется верным,
// а не будет молча выдавать мусор.
func Cosine(a, b []float32) float32 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}

	var dot, normA, normB float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		normA += x * x
		normB += y * y
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return float32(dot / (math.Sqrt(normA) * math.Sqrt(normB)))
}
