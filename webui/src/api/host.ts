// Настройки сервера: время и сеть.
//
// Всё это выполняет не бэкенд, а отдельная служба на хосте (агент), поэтому
// у каждого ответа есть признак доступности: если агент не установлен,
// страница показывает понятное объяснение, а не ошибку на каждом действии.
import api from './client'

export interface Address {
  address: string
  prefix: number
}

export interface NetworkInterface {
  name: string
  mac: string
  state: string
  addresses: Address[]
}

export interface NetworkConfig {
  mode: 'dhcp' | 'static' | string
  interface: string
  addresses: Address[]
  gateway: string
  dns: string[]
  file: string
}

export interface NetworkState {
  config: NetworkConfig
  interfaces: NetworkInterface[]
}

export interface TimeState {
  timezone: string
  ntp_enabled: boolean
  synchronized: boolean
  servers: string[]
  server_mode: boolean
  service: string
  local_time: string
  tracking?: string
}

export interface HostStatus {
  available: boolean
  time?: TimeState
  network?: NetworkState
  error?: string
}

export interface ApplyNetworkRequest {
  mode: 'dhcp' | 'static'
  interface: string
  address?: string
  prefix?: number
  gateway?: string
  dns?: string[]
  confirm?: boolean
}

export interface TimezoneList {
  total: number
  // Бэкенд отдаёт и плоский список, и разбивку по регионам. Для выбора
  // удобнее плоский: группировку по первой части имени делает страница.
  regions: Record<string, string[]>
  zones: string[]
}

/** Контейнер стека: что запущено и из какого образа. */
export interface ComposeContainer {
  service: string
  name: string
  state: string
  status: string
  image: string
}

/**
 * Состояние сборки или запуска.
 *
 * Сборка длится минуты, поэтому сервер отвечает сразу, а ход работы
 * читается опросом: state = running | done | error | idle.
 */
export interface ComposeJob {
  state: string
  action: string
  services: string[]
  step: string
  started_at: string
  finished_at: string
  error: string
  output: string
}

/** Профили compose, которые нужны сервисам вне базового набора. */
export const SERVICE_PROFILES: Record<string, string[]> = {
  'ai-detector': ['detection'],
  'frame-publisher': ['detection'],
  minio: ['minio'],
  asterisk: ['sip'],
  proxy: ['tls'],
}

/** Модель, установленная в Ollama. */
export interface OllamaModel {
  name: string
  size: string
  modified: string
}

/** Состояние загрузки модели. */
export interface OllamaJob {
  state: string
  model: string
  started_at: string
  finished_at: string
  error: string
}

/**
 * Состояние языковой модели: настройки в .env, что скачано, идёт ли
 * загрузка. Значения читает и пишет агент на хосте — файл бэкенду недоступен.
 */
export interface HostLlmState {
  available: boolean
  values?: Record<string, string>
  models: OllamaModel[]
  job?: OllamaJob
  error?: string
}

// Ответ на изменение сети: при ошибке бэкенд возвращает и текущее состояние,
// чтобы оператор сразу видел, откатились настройки или нет.
export interface NetworkUpdateResult {
  ok?: boolean
  warning?: string
  error?: string
  network?: NetworkState
}

export const hostAPI = {
  status: () => api.get<HostStatus>('/settings/host'),

  updateTime: (data: { timezone?: string; servers?: string[]; server_mode?: boolean }) =>
    api.patch<{ ok: boolean; warning?: string; time?: TimeState }>('/settings/host/time', data),

  // Изменение сети применяется с откатом: связь на минуту может пропасть,
  // поэтому таймаут у запроса увеличен.
  updateNetwork: (data: ApplyNetworkRequest) =>
    api.patch<NetworkUpdateResult>('/settings/host/network', data, { timeout: 180000 }),

  timezones: () => api.get<TimezoneList>('/settings/host/timezones'),

  // Управление сервисами стека. Всё выполняет агент на хосте: у бэкенда
  // нет доступа к docker. Действия асинхронные — сервер сразу отвечает
  // состоянием running, а итог читается через composeStatus.
  composeContainers: () =>
    api.get<{ available: boolean; containers: ComposeContainer[] }>(
      '/settings/host/compose/containers',
    ),
  composeStatus: () =>
    api.get<{ available: boolean; job: ComposeJob }>('/settings/host/compose/status'),
  composeBuild: (services: string[]) =>
    api.post<{ job: ComposeJob }>('/settings/host/compose/build', { services }),
  composeUp: (services: string[], profiles: string[] = []) =>
    api.post<{ job: ComposeJob }>('/settings/host/compose/up', { services, profiles }),
  composePull: (services: string[]) =>
    api.post<{ job: ComposeJob }>('/settings/host/compose/pull', { services }),

  // Языковая модель: настройки в .env и загрузка моделей в Ollama.
  llmStatus: () => api.get<HostLlmState>('/settings/host/llm'),
  llmUpdate: (values: Record<string, string>) =>
    api.patch<{ values: Record<string, string>; restart_required: boolean }>(
      '/settings/host/llm',
      { values },
    ),
  llmPull: (model: string) =>
    api.post<{ job: OllamaJob }>('/settings/host/llm/pull', { model }),
}
