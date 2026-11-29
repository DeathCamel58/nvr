import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  ActivityIndicator,
  FlatList,
  Image,
  Modal,
  Pressable,
  ScrollView,
  StyleSheet,
  Text,
  TextInput,
  View,
} from 'react-native';
import Video from 'react-native-video';
import { useTranslation } from 'react-i18next';

import { useApp } from '../state/AppContext';
import { describeNetworkError } from '../net/api';
import type { KnownFaceBrief, KnownPlateBrief, SemanticMatch } from '../net/api';
import { joinUrl } from '../net/address';
import { colors, radius, spacing } from '../theme';
import { describeObjectClass } from '../events';
import type { Recording } from '../types';

/** Периоды поиска в днях. Сервер принимает не больше 92 дней за запрос. */
const PERIODS: Array<{ days: number; labelKey: string }> = [
  { days: 1, labelKey: 'search.periodDay' },
  { days: 7, labelKey: 'search.periodWeek' },
  { days: 30, labelKey: 'search.periodMonth' },
];

/** Что показывать в выдаче: всё, только лица или только номера. */
type ClassFilter = 'all' | 'face' | 'plate';

const FILTERS: Array<{ value: ClassFilter; labelKey: string }> = [
  { value: 'all', labelKey: 'search.filterAll' },
  { value: 'face', labelKey: 'search.filterFaces' },
  { value: 'plate', labelKey: 'search.filterPlates' },
];

/** Дата в виде ГГГГ-ММ-ДД по местному времени телефона. */
function isoDate(date: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

/** Время события: «30.11, 20:38». */
function formatEventTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(date.getDate())}.${pad(date.getMonth() + 1)}, ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/**
 * Поиск по архиву с телефона.
 *
 * Отвечает на вопрос «где это было», а не «какое видео есть»: оператор
 * пишет фразу обычными словами («красная машина», «человек с сумкой»),
 * сервер сравнивает её с признаками и векторами кадров и возвращает
 * найденные события с временем и камерой.
 *
 * Лица и номера — отдельные кнопки выбора: человек берётся из справочника
 * лиц, машина — из справочника номеров. Тогда запрос уходит по имени, и
 * сервер ищет по метке, а не по «похожему типу сцены».
 */
export default function SearchScreen({ onBack }: { onBack: () => void }) {
  const { t } = useTranslation();
  const { client, current, token } = useApp();

  const [query, setQuery] = useState('');
  const [periodDays, setPeriodDays] = useState(7);
  const [filter, setFilter] = useState<ClassFilter>('all');
  const [results, setResults] = useState<SemanticMatch[]>([]);
  const [searched, setSearched] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Справочники для выбора лица и номера. Если прав на них нет или списки
  // пусты, кнопки просто не показываются — поиск работает и без них.
  const [faces, setFaces] = useState<KnownFaceBrief[]>([]);
  const [plates, setPlates] = useState<KnownPlateBrief[]>([]);
  const [picker, setPicker] = useState<'faces' | 'plates' | null>(null);

  // Проигрывание найденного кадра: запись и секунда внутри неё.
  const [playing, setPlaying] = useState<Recording | null>(null);
  const [seekTo, setSeekTo] = useState(0);
  const [playError, setPlayError] = useState<string | null>(null);
  const playerRef = useRef<any>(null);

  useEffect(() => {
    if (!client) return;
    let cancelled = false;
    (async () => {
      try {
        const list = await client.listFaces();
        if (!cancelled) setFaces(list);
      } catch {
        // Нет прав на распознавание — выбор лица не нужен.
      }
      try {
        const list = await client.listPlates();
        if (!cancelled) setPlates(list);
      } catch {
        // То же для номеров.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [client]);

  const runSearch = useCallback(
    async (text: string) => {
      const phrase = text.trim();
      if (!client || !phrase) return;
      setLoading(true);
      setError(null);
      try {
        const now = new Date();
        const from = new Date(now);
        from.setDate(from.getDate() - (periodDays - 1));
        const page = await client.searchArchive({
          q: phrase,
          fromDate: isoDate(from),
          toDate: isoDate(now),
        });
        setResults(page.results || []);
        setSearched(true);
      } catch (err) {
        setResults([]);
        setSearched(true);
        const message = describeNetworkError(err);
        setError(
          message.includes('503') || /unavailable|недоступ/i.test(message)
            ? t('search.unavailable')
            : message || t('search.failed'),
        );
      } finally {
        setLoading(false);
      }
    },
    [client, periodDays, t],
  );

  const pickFace = (face: KnownFaceBrief) => {
    setPicker(null);
    setQuery(face.name);
    void runSearch(face.name);
  };

  const pickPlate = (plate: KnownPlateBrief) => {
    setPicker(null);
    setQuery(plate.plate);
    void runSearch(plate.plate);
  };

  /**
   * Открыть найденный кадр в плеере.
   *
   * Событие лежит внутри записи, поэтому сначала берём саму запись (у неё
   * свежая ссылка на файл), а позицию считаем как разницу между временем
   * события и началом записи.
   */
  const openMatch = async (match: SemanticMatch) => {
    if (!client || !match.recording_id) {
      setError(t('search.noRecording'));
      return;
    }
    try {
      const recording = await client.getRecording(match.recording_id);
      const start = new Date(recording.start_time).getTime();
      const at = new Date(match.timestamp).getTime();
      const offset = Number.isFinite(start) && Number.isFinite(at)
        ? Math.max(0, Math.floor((at - start) / 1000))
        : 0;
      setPlayError(null);
      setSeekTo(offset);
      setPlaying(recording);
    } catch (err) {
      setError(describeNetworkError(err));
    }
  };

  const playbackUrl = useMemo(() => {
    if (!playing?.url || !token) return null;
    const full = joinUrl(current?.baseUrl ?? '', playing.url);
    const separator = full.includes('?') ? '&' : '?';
    return `${full}${separator}jwt=${encodeURIComponent(token)}`;
  }, [playing, token, current]);

  /**
   * Строки окна выбора.
   *
   * Лица и номера приведены к одному виду: список рисуется одной лентой,
   * и разбираться с двумя разными типами в разметке незачем.
   */
  const pickerRows = useMemo(() => {
    if (picker === 'faces') {
      return faces.map((face) => ({
        id: face.id,
        primary: face.name,
        secondary: face.note,
        onPick: () => pickFace(face),
      }));
    }
    if (picker === 'plates') {
      return plates.map((plate) => ({
        id: plate.id,
        primary: plate.plate,
        secondary: plate.owner,
        onPick: () => pickPlate(plate),
      }));
    }
    return [];
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [picker, faces, plates]);

  const visible = useMemo(
    () =>
      results.filter((item) => (
        filter === 'all' ? true : item.object_class === filter
      )),
    [results, filter],
  );

  if (playing) {
    return (
      <View style={styles.container}>
        <View style={styles.playerBox}>
          {playbackUrl ? (
            <Video
              ref={playerRef}
              source={{ uri: playbackUrl }}
              style={styles.player}
              resizeMode="contain"
              controls
              paused={false}
              // Кадр открывается не с начала записи: сразу перематываем на
              // время события, иначе оператор искал бы его вручную.
              onLoad={() => {
                if (seekTo > 0) playerRef.current?.seek(seekTo, 0);
              }}
              onError={() => setPlayError(t('archive.playbackFailed'))}
            />
          ) : (
            <View style={styles.playerPlaceholder}>
              <Text style={styles.placeholderText}>
                {t('archive.fileLinkUnavailable')}
              </Text>
            </View>
          )}
        </View>

        {playError && (
          <View style={styles.warning}>
            <Text style={styles.warningText}>{playError}</Text>
          </View>
        )}

        <View style={styles.playerInfo}>
          <Text style={styles.recordTitle}>
            {playing.camera_name || t('search.playerTitle')}
          </Text>
          <Text style={styles.recordMeta}>
            {formatEventTime(playing.start_time)} ·{' '}
            {Math.floor(playing.duration / 60)}:
            {String(Math.floor(playing.duration % 60)).padStart(2, '0')}
          </Text>
        </View>

        <Pressable
          style={styles.backButton}
          onPress={() => {
            setPlaying(null);
            setPlayError(null);
            setSeekTo(0);
          }}
        >
          <Text style={styles.backButtonText}>{t('search.backToResults')}</Text>
        </Pressable>
      </View>
    );
  }

  return (
    <View style={styles.container}>
      <View style={styles.header}>
        <Text style={styles.title}>{t('search.title')}</Text>
        <Text style={styles.subtitle}>{t('search.subtitle')}</Text>
      </View>

      <View style={styles.searchRow}>
        <TextInput
          style={styles.searchInput}
          value={query}
          onChangeText={setQuery}
          placeholder={t('search.placeholder')}
          placeholderTextColor={colors.textMuted}
          autoCorrect={false}
          autoCapitalize="none"
          returnKeyType="search"
          onSubmitEditing={() => void runSearch(query)}
        />
        <Pressable
          style={[styles.searchButton, loading && styles.searchButtonBusy]}
          disabled={loading || !query.trim()}
          onPress={() => void runSearch(query)}
        >
          <Text style={styles.searchButtonText}>{t('search.action')}</Text>
        </Pressable>
      </View>

      {/* Период: сервер считает даты включительно, поэтому «день» — это
          сегодня, «неделя» — семь дней включая сегодняшний. */}
      <ScrollView
        horizontal
        showsHorizontalScrollIndicator={false}
        contentContainerStyle={styles.filters}
      >
        {PERIODS.map((item) => {
          const active = periodDays === item.days;
          return (
            <Pressable
              key={item.days}
              style={[styles.chip, active && styles.chipActive]}
              onPress={() => setPeriodDays(item.days)}
            >
              <Text style={[styles.chipText, active && styles.chipTextActive]}>
                {t(item.labelKey)}
              </Text>
            </Pressable>
          );
        })}

        {faces.length > 0 && (
          <Pressable style={styles.chip} onPress={() => setPicker('faces')}>
            <Text style={styles.chipText}>{t('search.pickFace')}</Text>
          </Pressable>
        )}
        {plates.length > 0 && (
          <Pressable style={styles.chip} onPress={() => setPicker('plates')}>
            <Text style={styles.chipText}>{t('search.pickPlate')}</Text>
          </Pressable>
        )}
      </ScrollView>

      {/* Что показывать: всё, лица или номера. Фильтр по классу объекта —
          поверх найденного, чтобы не терять остальные совпадения запроса. */}
      {results.length > 0 && (
        <ScrollView
          horizontal
          showsHorizontalScrollIndicator={false}
          contentContainerStyle={styles.filters}
        >
          {FILTERS.map((item) => {
            const active = filter === item.value;
            return (
              <Pressable
                key={item.value}
                style={[styles.chip, active && styles.chipActive]}
                onPress={() => setFilter(item.value)}
              >
                <Text style={[styles.chipText, active && styles.chipTextActive]}>
                  {t(item.labelKey)}
                </Text>
              </Pressable>
            );
          })}
        </ScrollView>
      )}

      {error && (
        <View style={styles.errorBox}>
          <Text style={styles.errorText}>{error}</Text>
        </View>
      )}

      {loading && (
        <View style={styles.centered}>
          <ActivityIndicator color={colors.primary} />
          <Text style={styles.centeredText}>{t('search.loading')}</Text>
        </View>
      )}

      {!loading && !searched && (
        <View style={styles.centered}>
          <Text style={styles.centeredText}>{t('search.idle')}</Text>
        </View>
      )}

      {!loading && searched && (
        <FlatList
          data={visible}
          keyExtractor={(item) => item.event_id}
          contentContainerStyle={styles.list}
          ListHeaderComponent={
            <Text style={styles.found}>
              {t('search.found', { count: visible.length })}
            </Text>
          }
          ListEmptyComponent={
            <View style={styles.centered}>
              <Text style={styles.centeredText}>{t('search.empty')}</Text>
              <Text style={styles.hint}>{t('search.emptyHint')}</Text>
            </View>
          }
          renderItem={({ item }) => (
            <Pressable style={styles.card} onPress={() => void openMatch(item)}>
              {baseUrlOk(current?.baseUrl, token) ? (
                <Image
                  style={styles.snapshot}
                  source={{
                    uri: `${current?.baseUrl}/api/v1/events/${item.event_id}/snapshot?jwt=${encodeURIComponent(token ?? '')}`,
                  }}
                  resizeMode="cover"
                />
              ) : null}
              <View style={styles.cardBody}>
                <View style={styles.cardTop}>
                  <Text style={styles.cardTime}>
                    {formatEventTime(item.timestamp)}
                  </Text>
                  <Text style={styles.cardScore}>
                    {item.score > 0
                      ? t('search.score', { score: Math.round(item.score * 100) })
                      : ''}
                  </Text>
                </View>
                <Text style={styles.cardCamera} numberOfLines={1}>
                  {item.camera_name || t('archive.camera')} ·{' '}
                  {describeObjectClass(item.object_class, t)}
                </Text>
                {/* Имя из справочника — главное, что ищет оператор
                    («когда видели Катю»), поэтому отдельной строкой. */}
                {item.matched_name ? (
                  <Text style={styles.cardName} numberOfLines={1}>
                    {item.matched_name}
                  </Text>
                ) : null}
                {item.caption ? (
                  <Text style={styles.cardCaption} numberOfLines={2}>
                    {item.caption}
                  </Text>
                ) : null}
              </View>
            </Pressable>
          )}
        />
      )}

      <Pressable style={styles.backButton} onPress={onBack}>
        <Text style={styles.backButtonText}>{t('search.toCameras')}</Text>
      </Pressable>

      {/* Выбор лица или номера из справочника: запрос уходит по имени,
          сервер ищет по метке. Для номера берём текст номера, а не
          владельца: так находится именно эта машина. */}
      <Modal
        visible={picker !== null}
        animationType="slide"
        transparent
        onRequestClose={() => setPicker(null)}
      >
        <View style={styles.modalBackdrop}>
          <View style={styles.modalCard}>
            <Text style={styles.modalTitle}>
              {picker === 'faces'
                ? t('search.pickFaceTitle')
                : t('search.pickPlateTitle')}
            </Text>
            <FlatList
              data={pickerRows}
              keyExtractor={(item) => item.id}
              style={styles.modalList}
              ListEmptyComponent={
                <Text style={styles.hint}>{t('search.pickEmpty')}</Text>
              }
              renderItem={({ item }) => (
                <Pressable style={styles.modalRow} onPress={item.onPick}>
                  <Text style={styles.modalRowTitle}>{item.primary}</Text>
                  {item.secondary ? (
                    <Text style={styles.modalRowNote} numberOfLines={1}>
                      {item.secondary}
                    </Text>
                  ) : null}
                </Pressable>
              )}
            />
            <Pressable
              style={styles.modalCancel}
              onPress={() => setPicker(null)}
            >
              <Text style={styles.modalCancelText}>{t('search.pickCancel')}</Text>
            </Pressable>
          </View>
        </View>
      </Modal>
    </View>
  );
}

/** Можно ли строить ссылку на снимок: нужны и адрес сервера, и токен. */
function baseUrlOk(baseUrl: string | undefined, token: string | null): boolean {
  return Boolean(baseUrl && token);
}

const styles = StyleSheet.create({
  container: { flex: 1, backgroundColor: colors.background },
  header: { padding: spacing.lg, paddingBottom: spacing.sm },
  title: { fontSize: 24, fontWeight: '700', color: colors.text },
  subtitle: { fontSize: 13, color: colors.textSecondary, marginTop: spacing.xs },

  searchRow: {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.sm,
    marginHorizontal: spacing.lg,
    marginBottom: spacing.sm,
  },
  searchInput: {
    flex: 1,
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    paddingHorizontal: spacing.md,
    paddingVertical: spacing.sm,
    color: colors.text,
    fontSize: 14,
  },
  searchButton: {
    paddingHorizontal: spacing.lg,
    paddingVertical: spacing.md,
    borderRadius: radius.md,
    backgroundColor: colors.primary,
  },
  searchButtonBusy: { opacity: 0.6 },
  searchButtonText: { color: '#fff', fontSize: 14, fontWeight: '600' },

  filters: {
    paddingHorizontal: spacing.lg,
    gap: spacing.sm,
    paddingBottom: spacing.sm,
  },
  chip: {
    borderWidth: 1,
    borderColor: colors.border,
    borderRadius: 999,
    paddingHorizontal: spacing.md,
    paddingVertical: spacing.sm,
    backgroundColor: colors.surface,
    maxWidth: 180,
  },
  chipActive: { borderColor: colors.primary, backgroundColor: `${colors.primary}22` },
  chipText: { fontSize: 13, color: colors.textSecondary },
  chipTextActive: { color: colors.text, fontWeight: '600' },

  list: { padding: spacing.lg, paddingTop: spacing.sm, gap: spacing.md },
  found: { color: colors.textSecondary, fontSize: 13, marginBottom: spacing.xs },
  card: {
    backgroundColor: colors.surface,
    borderRadius: radius.md,
    borderWidth: 1,
    borderColor: colors.border,
    overflow: 'hidden',
  },
  snapshot: {
    width: '100%',
    aspectRatio: 16 / 9,
    backgroundColor: '#000',
  },
  cardBody: { padding: spacing.md, gap: 2 },
  cardTop: { flexDirection: 'row', justifyContent: 'space-between' },
  cardTime: { fontSize: 14, fontWeight: '600', color: colors.text },
  cardScore: { fontSize: 12, color: colors.textSecondary },
  cardCamera: { fontSize: 12, color: colors.textSecondary },
  cardName: { fontSize: 13, fontWeight: '600', color: colors.primary },
  cardCaption: {
    fontSize: 12,
    lineHeight: 16,
    color: colors.textMuted,
    fontStyle: 'italic',
  },

  centered: {
    alignItems: 'center',
    justifyContent: 'center',
    paddingVertical: spacing.xxl,
    gap: spacing.sm,
  },
  centeredText: { color: colors.textSecondary, fontSize: 14 },
  hint: { color: colors.textMuted, fontSize: 12 },

  errorBox: {
    marginHorizontal: spacing.lg,
    marginBottom: spacing.sm,
    backgroundColor: 'rgba(239,68,68,0.12)',
    borderWidth: 1,
    borderColor: colors.danger,
    borderRadius: radius.md,
    padding: spacing.md,
  },
  errorText: { color: colors.text, fontSize: 13 },

  playerBox: { width: '100%', aspectRatio: 16 / 9, backgroundColor: '#000' },
  player: { width: '100%', height: '100%' },
  playerPlaceholder: { flex: 1, alignItems: 'center', justifyContent: 'center' },
  placeholderText: { color: colors.textSecondary, fontSize: 14 },
  playerInfo: { padding: spacing.lg, gap: spacing.xs },
  recordTitle: { fontSize: 18, fontWeight: '700', color: colors.text },
  recordMeta: { fontSize: 13, color: colors.textSecondary },
  warning: {
    margin: spacing.lg,
    marginBottom: 0,
    backgroundColor: 'rgba(245,158,11,0.12)',
    borderWidth: 1,
    borderColor: colors.warning,
    borderRadius: radius.md,
    padding: spacing.md,
  },
  warningText: { color: colors.text, fontSize: 13, lineHeight: 19 },

  backButton: {
    margin: spacing.lg,
    borderWidth: 1,
    borderColor: colors.primary,
    borderRadius: radius.md,
    paddingVertical: spacing.md,
    alignItems: 'center',
  },
  backButtonText: { color: colors.text, fontSize: 15, fontWeight: '500' },

  modalBackdrop: {
    flex: 1,
    backgroundColor: 'rgba(0,0,0,0.6)',
    justifyContent: 'flex-end',
  },
  modalCard: {
    backgroundColor: colors.surface,
    borderTopLeftRadius: radius.lg,
    borderTopRightRadius: radius.lg,
    padding: spacing.lg,
    maxHeight: '70%',
    gap: spacing.sm,
  },
  modalTitle: { fontSize: 16, fontWeight: '700', color: colors.text },
  modalList: { maxHeight: '70%' },
  modalRow: {
    paddingVertical: spacing.md,
    borderBottomWidth: StyleSheet.hairlineWidth,
    borderBottomColor: colors.border,
  },
  modalRowTitle: { fontSize: 15, color: colors.text, fontWeight: '600' },
  modalRowNote: { fontSize: 12, color: colors.textSecondary, marginTop: 2 },
  modalCancel: {
    marginTop: spacing.sm,
    alignItems: 'center',
    paddingVertical: spacing.md,
  },
  modalCancelText: { color: colors.primary, fontSize: 15, fontWeight: '600' },
});
