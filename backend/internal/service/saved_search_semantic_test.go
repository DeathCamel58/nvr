package service

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

// fakeEmbedder возвращает заданный вектор: тесту не нужна модель,
// проверяется логика сравнения и порога.
type fakeEmbedder struct {
	vector []float32
	model  string
	err    error
	calls  int
}

func (f *fakeEmbedder) EmbedText(context.Context, string) ([]float32, string, float64, float64, error) {
	f.calls++
	if f.err != nil {
		return nil, "", 0, 0, f.err
	}
	return f.vector, f.model, 0, 0, nil
}

func semanticService(embedder TextEmbedder) *SavedSearchService {
	svc := &SavedSearchService{
		reloadEvery:  0,
		queryVectors: make(map[string]cachedQueryVector),
	}
	if embedder != nil {
		svc.embedder = embedder
	}
	return svc
}

func TestMatchSemantic(t *testing.T) {
	embedder := &fakeEmbedder{vector: []float32{1, 0, 0}, model: "test-model"}
	svc := semanticService(embedder)

	search := SavedSearch{
		ID:        uuid.NewString(),
		QueryText: "красная машина",
		Notify:    true,
		Semantic:  true,
		MinScore:  0.5,
	}

	// Близкий вектор: косинус 1 — событие подходит.
	near := EventFeatures{
		CameraID:       uuid.New(),
		Embedding:      []float32{1, 0, 0},
		EmbeddingModel: "test-model",
	}
	if !svc.matchesSemantic(search, near) {
		t.Error("близкий вектор должен совпадать")
	}

	// Далёкий вектор: косинус 0 — ниже порога.
	far := near
	far.Embedding = []float32{0, 1, 0}
	if svc.matchesSemantic(search, far) {
		t.Error("далёкий вектор не должен совпадать")
	}

	// Другая модель: векторы несравнимы, даже если числа совпали.
	other := near
	other.EmbeddingModel = "another-model"
	if svc.matchesSemantic(search, other) {
		t.Error("векторы разных моделей сравнивать нельзя")
	}

	// Кэш: вектор запроса посчитан один раз, а не на каждое событие.
	if embedder.calls != 1 {
		t.Errorf("модель вызвана %d раз, ожидался 1", embedder.calls)
	}
}

func TestMatchSemanticWithoutEmbedding(t *testing.T) {
	svc := semanticService(&fakeEmbedder{vector: []float32{1, 0}})
	search := SavedSearch{ID: uuid.NewString(), QueryText: "машина", Notify: true, Semantic: true, MinScore: 0.2}

	// У события нет вектора (детектор их не считает) — смысловое
	// совпадение невозможно, лучше промолчать.
	if svc.matchesSemantic(search, EventFeatures{}) {
		t.Error("без вектора события совпадения быть не должно")
	}
}

func TestMatchNonSemanticIgnoresVector(t *testing.T) {
	// Обычный поиск не должен зависеть от модели вовсе.
	svc := semanticService(nil)
	search := SavedSearch{Notify: true}
	if !svc.matchesSemantic(search, EventFeatures{}) {
		t.Error("поиск по точным признакам не требует вектора")
	}
}
