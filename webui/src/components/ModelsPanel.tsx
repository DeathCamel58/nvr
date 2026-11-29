// Вкладка «Модели и образы» на странице настроек сервера.
//
// Показывает, что реально запущено на хосте, и позволяет пересобрать,
// обновить и перезапустить сервисы. Всё выполняет агент на хосте: у
// бэкенда нет доступа к docker, и это сделано намеренно.
//
// Сборка образов занимает минуты, поэтому действия не блокируют страницу:
// сервер отвечает состоянием running, а ход работы читается опросом.
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckCircle2, Download, Hammer, Loader2, Play, RefreshCw, XCircle,
} from 'lucide-react'
import { useToast } from '../context/ToastContext'
import LlmCard from './LlmCard'
import {
  hostAPI, SERVICE_PROFILES,
  type ComposeContainer, type ComposeJob,
} from '../api/host'

const cardStyle: React.CSSProperties = {
  background: 'var(--card-bg, #1a1d23)',
  border: '1px solid var(--border, #2a2d35)',
  borderRadius: 12,
  padding: 20,
  marginBottom: 16,
}

const hintStyle: React.CSSProperties = {
  fontSize: 12,
  color: 'var(--text-secondary, #9aa0aa)',
  marginTop: 6,
  lineHeight: 1.5,
}

const buttonStyle: React.CSSProperties = {
  display: 'inline-flex',
  alignItems: 'center',
  gap: 6,
  padding: '6px 12px',
  borderRadius: 8,
  border: '1px solid var(--border, #2a2d35)',
  background: 'var(--input-bg, #12141a)',
  color: 'var(--text, #e6e8eb)',
  fontSize: 13,
  fontWeight: 500,
  cursor: 'pointer',
}

const primaryButtonStyle: React.CSSProperties = {
  ...buttonStyle,
  background: 'var(--accent, #3b82f6)',
  borderColor: 'var(--accent, #3b82f6)',
  color: '#fff',
}

/** Профили compose для сервиса: без них сервисы под профилем не поднимутся. */
function profilesFor(service: string): string[] {
  return SERVICE_PROFILES[service] ?? []
}

export default function ModelsPanel() {
  const { t } = useTranslation()
  const { success, error: toastError } = useToast()

  const [containers, setContainers] = useState<ComposeContainer[]>([])
  const [loaded, setLoaded] = useState(false)
  const [job, setJob] = useState<ComposeJob | null>(null)
  const [error, setError] = useState('')
  const [pending, setPending] = useState('')

  // Признак запущенной работы держим в ref: опрос идёт по таймеру,
  // и замыкание не должно зависеть от перерисовки.
  const runningRef = useRef(false)

  const loadContainers = useCallback(async () => {
    try {
      const res = await hostAPI.composeContainers()
      setContainers(res.data.containers ?? [])
      setError('')
    } catch (err) {
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ??
        t('modelsPanel.loadFailed')
      setError(message)
    } finally {
      setLoaded(true)
    }
  }, [t])

  const loadStatus = useCallback(async () => {
    try {
      const res = await hostAPI.composeStatus()
      const next = res.data.job ?? null
      setJob(next)
      const running = next?.state === 'running'
      // Работа только что закончилась — перечитываем список контейнеров:
      // до этого он показывал прежние образы и состояния.
      if (runningRef.current && !running) {
        runningRef.current = false
        setPending('')
        if (next?.state === 'error') {
          toastError(next.error || t('modelsPanel.jobFailed'))
        } else {
          success(t('modelsPanel.jobDone'))
        }
        void loadContainers()
      }
      runningRef.current = running
    } catch {
      // Ошибка опроса не критична: следующий тик повторит.
    }
  }, [loadContainers, success, toastError, t])

  useEffect(() => {
    void loadContainers()
    void loadStatus()
  }, [loadContainers, loadStatus])

  useEffect(() => {
    const timer = setInterval(() => {
      // Опрашиваем только пока идёт работа: в простое это лишние запросы
      // к агенту каждые несколько секунд.
      if (runningRef.current || pending !== '') void loadStatus()
    }, 2500)
    return () => clearInterval(timer)
  }, [loadStatus, pending])

  /** Запускает действие и запоминает, что именно ждём. */
  const start = useCallback(async (
    kind: 'build' | 'up' | 'pull',
    services: string[],
    key: string,
  ) => {
    setPending(key)
    try {
      // Профили берём только у тех сервисов, которые в этом стеке реально
      // есть: иначе «перезапустить всё» поднимало бы MinIO или SIP там,
      // где их не настраивали.
      const profiles = services.length > 0
        ? services.flatMap(profilesFor)
        : Array.from(new Set(
            containers.flatMap((container) => SERVICE_PROFILES[container.service] ?? []),
          ))
      if (kind === 'build') await hostAPI.composeBuild(services)
      else if (kind === 'pull') await hostAPI.composePull(services)
      else await hostAPI.composeUp(services, profiles)
      runningRef.current = true
      void loadStatus()
    } catch (err) {
      setPending('')
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ??
        t('modelsPanel.actionFailed')
      toastError(message)
    }
  }, [loadStatus, toastError, t, containers])

  const busy = job?.state === 'running' || pending !== ''

  return (
    <>
      <LlmCard />

      <div style={cardStyle}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 6 }}>
          <RefreshCw size={18} style={{ color: 'var(--accent)' }} />
          <strong>{t('modelsPanel.title')}</strong>
        </div>
        <div style={hintStyle}>{t('modelsPanel.hint')}</div>

        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 14 }}>
          <button
            style={primaryButtonStyle}
            disabled={busy}
            onClick={() => void start('build', [], 'build-all')}
          >
            {pending === 'build-all'
              ? <Loader2 size={14} className="spin" />
              : <Hammer size={14} />}
            {t('modelsPanel.buildAll')}
          </button>
          <button
            style={buttonStyle}
            disabled={busy}
            onClick={() => void start('pull', [], 'pull-all')}
          >
            {pending === 'pull-all'
              ? <Loader2 size={14} className="spin" />
              : <Download size={14} />}
            {t('modelsPanel.pullAll')}
          </button>
          <button
            style={buttonStyle}
            disabled={busy}
            onClick={() => void start('up', [], 'up-all')}
          >
            {pending === 'up-all'
              ? <Loader2 size={14} className="spin" />
              : <Play size={14} />}
            {t('modelsPanel.restartAll')}
          </button>
        </div>

        {error !== '' && (
          <div style={{ marginTop: 12, color: 'var(--danger, #ff453a)', fontSize: 13 }}>
            {error}
          </div>
        )}
      </div>

      {job && job.state !== 'idle' && (
        <div style={cardStyle}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 8 }}>
            {job.state === 'running' && <Loader2 size={16} className="spin" />}
            {job.state === 'done' && (
              <CheckCircle2 size={16} style={{ color: 'var(--success, #30d158)' }} />
            )}
            {job.state === 'error' && (
              <XCircle size={16} style={{ color: 'var(--danger, #ff453a)' }} />
            )}
            <strong>{t(`modelsPanel.job_${job.state}`)}</strong>
            <span style={{ fontSize: 12, opacity: 0.75 }}>
              {job.step}
              {job.started_at ? ` · ${job.started_at.replace('T', ' ')}` : ''}
            </span>
          </div>
          {job.error && (
            <div style={{ color: 'var(--danger, #ff453a)', fontSize: 13, whiteSpace: 'pre-wrap' }}>
              {job.error}
            </div>
          )}
          {job.output && (
            <pre style={{
              margin: 0,
              marginTop: 8,
              maxHeight: 220,
              overflow: 'auto',
              fontSize: 11,
              lineHeight: 1.45,
              background: 'var(--input-bg, #12141a)',
              padding: 10,
              borderRadius: 8,
              whiteSpace: 'pre-wrap',
            }}>
              {job.output}
            </pre>
          )}
        </div>
      )}

      <div style={cardStyle}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 12 }}>
          <strong>{t('modelsPanel.containers')}</strong>
          <button
            style={{ ...buttonStyle, marginLeft: 'auto' }}
            onClick={() => void loadContainers()}
          >
            <RefreshCw size={14} /> {t('modelsPanel.refresh')}
          </button>
        </div>

        {!loaded ? (
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', fontSize: 13 }}>
            <Loader2 size={14} className="spin" /> {t('modelsPanel.loading')}
          </div>
        ) : containers.length === 0 ? (
          <div style={{ fontSize: 13, opacity: 0.8 }}>{t('modelsPanel.empty')}</div>
        ) : (
          <div style={{ overflowX: 'auto' }}>
            <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
              <thead>
                <tr style={{ textAlign: 'left', color: 'var(--text-secondary, #9aa0aa)' }}>
                  <th style={{ padding: '6px 8px' }}>{t('modelsPanel.service')}</th>
                  <th style={{ padding: '6px 8px' }}>{t('modelsPanel.state')}</th>
                  <th style={{ padding: '6px 8px' }}>{t('modelsPanel.image')}</th>
                  <th style={{ padding: '6px 8px' }} />
                </tr>
              </thead>
              <tbody>
                {containers.map((container) => {
                  const ok = container.state === 'running'
                  return (
                    <tr key={container.service} style={{ borderTop: '1px solid var(--border, #2a2d35)' }}>
                      <td style={{ padding: '8px', fontWeight: 500 }}>{container.service}</td>
                      <td style={{ padding: '8px' }}>
                        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
                          <span
                            style={{
                              width: 8,
                              height: 8,
                              borderRadius: '50%',
                              background: ok
                                ? 'var(--success, #30d158)'
                                : 'var(--danger, #ff453a)',
                            }}
                          />
                          {container.status || container.state}
                        </span>
                      </td>
                      <td style={{ padding: '8px', opacity: 0.85 }}>{container.image}</td>
                      <td style={{ padding: '8px', whiteSpace: 'nowrap', textAlign: 'right' }}>
                        <button
                          style={buttonStyle}
                          disabled={busy}
                          title={t('modelsPanel.rebuildHint')}
                          onClick={() => void start('build', [container.service], `build-${container.service}`)}
                        >
                          {pending === `build-${container.service}`
                            ? <Loader2 size={13} className="spin" />
                            : <Hammer size={13} />}
                          {t('modelsPanel.rebuild')}
                        </button>{' '}
                        <button
                          style={buttonStyle}
                          disabled={busy}
                          title={t('modelsPanel.restartHint')}
                          onClick={() => void start('up', [container.service], `up-${container.service}`)}
                        >
                          {pending === `up-${container.service}`
                            ? <Loader2 size={13} className="spin" />
                            : <Play size={13} />}
                          {t('modelsPanel.restart')}
                        </button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}

        <div style={hintStyle}>{t('modelsPanel.weightsHint')}</div>
      </div>
    </>
  )
}
