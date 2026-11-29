// Настройки языковой модели на странице «Модели».
//
// Значения живут в .env установки, поэтому читает и пишет их агент на
// хосте. Здесь только форма и понятные подсказки: адрес, модели, порог не
// нужен — он у сохранённых поисков свой.
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Brain, Download, Loader2, RotateCcw, Save } from 'lucide-react'
import { useToast } from '../context/ToastContext'
import { hostAPI, type HostLlmState } from '../api/host'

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

const inputStyle: React.CSSProperties = {
  width: '100%',
  padding: '8px 10px',
  borderRadius: 8,
  border: '1px solid var(--border, #2a2d35)',
  background: 'var(--input-bg, #12141a)',
  color: 'var(--text, #e6e8eb)',
  fontSize: 13,
  boxSizing: 'border-box',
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

// Адрес по умолчанию: бэкенд работает в host-сети, и имя сервиса ollama
// ему не резолвится — нужен адрес хоста.
const DEFAULT_ADDRESS = 'http://127.0.0.1:11434/v1'

export default function LlmCard() {
  const { t } = useTranslation()
  const { success, error: toastError } = useToast()

  const [state, setState] = useState<HostLlmState | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [pulling, setPulling] = useState(false)
  const [pullModel, setPullModel] = useState('')

  // Поля формы. Держим отдельно от ответа сервера: оператор правит их до
  // сохранения, а не после каждого запроса.
  const [enabled, setEnabled] = useState(false)
  const [address, setAddress] = useState('')
  const [model, setModel] = useState('')
  const [timeoutSec, setTimeoutSec] = useState('25')
  const [captionEnabled, setCaptionEnabled] = useState(false)
  const [captionModel, setCaptionModel] = useState('')

  const runningRef = useRef(false)

  const applyValues = useCallback((values: Record<string, string>) => {
    setAddress(values.AI_LLM_BASE_URL ?? '')
    setEnabled(Boolean(values.AI_LLM_BASE_URL))
    // Пустые значения в .env означают «действует значение по умолчанию»:
    // показываем именно его, иначе поле выглядит незаполненным и
    // непонятно, что применится.
    setModel(values.AI_LLM_MODEL || 'qwen2.5:3b-instruct')
    setTimeoutSec(values.AI_LLM_TIMEOUT_SEC || '25')
    setCaptionEnabled(values.AI_CAPTION_ENABLED === 'true')
    setCaptionModel(values.AI_CAPTION_MODEL || 'qwen2.5vl:3b')
  }, [])

  const load = useCallback(async () => {
    try {
      const res = await hostAPI.llmStatus()
      setState(res.data)
      if (res.data.values) applyValues(res.data.values)
      runningRef.current = res.data.job?.state === 'running'
    } catch (err) {
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ??
        t('modelsPanel.llmLoadFailed')
      toastError(message)
    } finally {
      setLoading(false)
    }
  }, [applyValues, toastError, t])

  useEffect(() => { void load() }, [load])

  // Пока идёт загрузка модели — опрашиваем состояние.
  useEffect(() => {
    const timer = setInterval(() => {
      if (runningRef.current) void load()
    }, 3000)
    return () => clearInterval(timer)
  }, [load])

  const save = useCallback(async () => {
    setSaving(true)
    try {
      const values: Record<string, string> = {
        // Флаг и адрес — одно и то же: пустой адрес выключает модель.
        AI_LLM_BASE_URL: enabled ? (address || DEFAULT_ADDRESS) : '',
        AI_LLM_MODEL: model || 'qwen2.5:3b-instruct',
        AI_LLM_TIMEOUT_SEC: timeoutSec || '25',
        AI_CAPTION_ENABLED: captionEnabled ? 'true' : 'false',
        AI_CAPTION_MODEL: captionModel || 'qwen2.5vl:3b',
      }
      const res = await hostAPI.llmUpdate(values)
      applyValues(res.data.values)
      if (res.data.restart_required) {
        success(t('modelsPanel.llmSavedRestart'))
      } else {
        success(t('modelsPanel.llmSaved'))
      }
    } catch (err) {
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ??
        t('modelsPanel.llmSaveFailed')
      toastError(message)
    } finally {
      setSaving(false)
    }
  }, [enabled, address, model, timeoutSec, captionEnabled, captionModel, applyValues, success, toastError, t])

  const restartBackend = useCallback(async () => {
    try {
      await hostAPI.composeUp(['backend'])
      success(t('modelsPanel.llmRestartStarted'))
    } catch {
      toastError(t('modelsPanel.actionFailed'))
    }
  }, [success, toastError, t])

  const pull = useCallback(async () => {
    const name = pullModel.trim()
    if (!name) return
    setPulling(true)
    try {
      await hostAPI.llmPull(name)
      runningRef.current = true
      success(t('modelsPanel.llmPullStarted', { model: name }))
      void load()
    } catch (err) {
      const message =
        (err as { response?: { data?: { error?: string } } })?.response?.data?.error ??
        t('modelsPanel.actionFailed')
      toastError(message)
    } finally {
      setPulling(false)
    }
  }, [pullModel, success, toastError, t, load])

  const job = state?.job
  if (job && job.state !== 'running' && runningRef.current) {
    // Загрузка только что закончилась: обновляем список моделей.
    runningRef.current = false
  }

  return (
    <div style={cardStyle}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 10, marginBottom: 6 }}>
        <Brain size={18} style={{ color: 'var(--accent)' }} />
        <strong>{t('modelsPanel.llmTitle')}</strong>
      </div>
      <div style={hintStyle}>{t('modelsPanel.llmHint')}</div>

      {loading ? (
        <div style={{ display: 'flex', gap: 8, alignItems: 'center', fontSize: 13, marginTop: 12 }}>
          <Loader2 size={14} className="spin" /> {t('modelsPanel.loading')}
        </div>
      ) : (
        <>
          {state?.error && (
            <div style={{ fontSize: 12, color: 'var(--danger, #ff453a)', marginTop: 10 }}>
              {state.error}
            </div>
          )}

          <label style={{ display: 'flex', gap: 8, alignItems: 'center', marginTop: 14, fontSize: 13 }}>
            <input
              type="checkbox"
              checked={enabled}
              onChange={(e) => {
                setEnabled(e.target.checked)
                if (e.target.checked && !address) setAddress(DEFAULT_ADDRESS)
              }}
            />
            {t('modelsPanel.llmEnable')}
          </label>

          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12, marginTop: 12 }}>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                {t('modelsPanel.llmAddress')}
              </label>
              <input
                style={inputStyle}
                value={address}
                disabled={!enabled}
                onChange={(e) => setAddress(e.target.value)}
                placeholder={DEFAULT_ADDRESS}
              />
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                {t('modelsPanel.llmModel')}
              </label>
              {/* Модель выбирается из скачанных, но можно вписать свою:
                  имя может появиться после загрузки. */}
              <input
                style={inputStyle}
                value={model}
                list="llm-models"
                disabled={!enabled}
                onChange={(e) => setModel(e.target.value)}
                placeholder="qwen2.5:3b-instruct"
              />
              <datalist id="llm-models">
                {(state?.models ?? []).map((item) => (
                  <option key={item.name} value={item.name} />
                ))}
              </datalist>
            </div>
            <div>
              <label style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                {t('modelsPanel.llmTimeout')}
              </label>
              <input
                style={inputStyle}
                value={timeoutSec}
                disabled={!enabled}
                onChange={(e) => setTimeoutSec(e.target.value.replace(/[^0-9]/g, ''))}
                placeholder="25"
              />
            </div>
            <div>
              <label style={{ display: 'flex', gap: 8, alignItems: 'center', fontSize: 12, marginTop: 24 }}>
                <input
                  type="checkbox"
                  checked={captionEnabled}
                  onChange={(e) => setCaptionEnabled(e.target.checked)}
                />
                {t('modelsPanel.llmCaption')}
              </label>
            </div>
            {captionEnabled && (
              <div>
                <label style={{ fontSize: 12, color: 'var(--text-secondary)' }}>
                  {t('modelsPanel.llmCaptionModel')}
                </label>
                <input
                  style={inputStyle}
                  value={captionModel}
                  list="llm-models"
                  onChange={(e) => setCaptionModel(e.target.value)}
                  placeholder="qwen2.5vl:3b"
                />
              </div>
            )}
          </div>

          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, marginTop: 14 }}>
            <button style={primaryButtonStyle} disabled={saving} onClick={() => void save()}>
              {saving ? <Loader2 size={14} className="spin" /> : <Save size={14} />}
              {t('modelsPanel.llmSave')}
            </button>
            <button style={buttonStyle} onClick={() => void restartBackend()}>
              <RotateCcw size={14} /> {t('modelsPanel.llmRestartNow')}
            </button>
          </div>

          <div style={{ marginTop: 18, paddingTop: 14, borderTop: '1px solid var(--border, #2a2d35)' }}>
            <div style={{ fontSize: 13, fontWeight: 500, marginBottom: 6 }}>
              {t('modelsPanel.llmDownloaded')}
            </div>
            {(state?.models ?? []).length === 0 ? (
              <div style={hintStyle}>{t('modelsPanel.llmNoModels')}</div>
            ) : (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, fontSize: 12 }}>
                {(state?.models ?? []).map((item) => (
                  <span
                    key={item.name}
                    style={{
                      padding: '3px 8px', borderRadius: 10,
                      border: '1px solid var(--border, #2a2d35)',
                    }}
                    title={`${item.size} · ${item.modified}`}
                  >
                    {item.name}
                  </span>
                ))}
              </div>
            )}

            <div style={{ display: 'flex', gap: 8, marginTop: 12, alignItems: 'center' }}>
              <input
                style={{ ...inputStyle, maxWidth: 260 }}
                value={pullModel}
                onChange={(e) => setPullModel(e.target.value)}
                placeholder="qwen2.5vl:3b"
              />
              <button style={buttonStyle} disabled={pulling || job?.state === 'running'} onClick={() => void pull()}>
                {job?.state === 'running' || pulling
                  ? <Loader2 size={14} className="spin" />
                  : <Download size={14} />}
                {t('modelsPanel.llmPull')}
              </button>
            </div>
            {job && job.state === 'running' && (
              <div style={hintStyle}>{t('modelsPanel.llmPulling', { model: job.model })}</div>
            )}
            {job && job.state === 'error' && (
              <div style={{ fontSize: 12, color: 'var(--danger, #ff453a)', marginTop: 6 }}>
                {job.error}
              </div>
            )}
          </div>
        </>
      )}
    </div>
  )
}
