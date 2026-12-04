import type { ReactNode } from 'react'
import { ArrowDownOutlined, ClockCircleOutlined, FileDoneOutlined, PauseCircleOutlined, WarningOutlined } from '@ant-design/icons'
import { fmtBytes } from '../../utils/format'

interface TransferOverviewProps {
  t: (key: string) => string
  downloaded: boolean
  summary: { active: number; waiting: number; paused: number; error: number; completed: number; completedToday: number; completedBytes: number }
  pendingCount: number
  speed: number
  statusFilter: string
  setStatusFilter: (value: string) => void
  storage: ReactNode
}

export function TransferOverview({
  t, downloaded, summary, pendingCount, speed, statusFilter, setStatusFilter, storage,
}: TransferOverviewProps) {
  const stages = [
    { key: 'active', label: t('filterActive'), count: summary.active, icon: <ArrowDownOutlined /> },
    { key: 'queued', label: t('filterQueued'), count: summary.waiting, icon: <ClockCircleOutlined /> },
    { key: 'paused', label: t('filterPaused'), count: summary.paused, icon: <PauseCircleOutlined /> },
    { key: 'error', label: t('filterError'), count: summary.error, icon: <WarningOutlined /> },
  ]
  const otherPending = pendingCount - stages.reduce((total, stage) => total + stage.count, 0)

  return (
    <section className="transfer-overview" aria-label={t('overview')}>
      <div className="transfer-card">
        <div className="transfer-label">
          {downloaded ? <FileDoneOutlined /> : <ArrowDownOutlined />}
          {t(downloaded ? 'totalSize' : 'downloadSpeed')}
        </div>
        <strong className="transfer-value">{downloaded ? fmtBytes(summary.completedBytes) : `${fmtBytes(speed)}/s`}</strong>
        {!downloaded && (
          <div className="transfer-track" aria-hidden="true">
            {stages.filter((stage) => stage.count > 0).map((stage) => (
              <span key={stage.key} data-stage={stage.key} style={{ flex: stage.count }} />
            ))}
            {otherPending > 0 && <span style={{ flex: otherPending }} />}
          </div>
        )}
        <div className="transfer-caption">
          {downloaded ? summary.completed : pendingCount} {t('tasks')}
        </div>
      </div>
      <div className="queue-overview">
        <div className="queue-overview-heading">
          <h2>{t(downloaded ? 'todayOverview' : 'queueStatus')}</h2>
          {storage}
        </div>
        {downloaded ? (
          <div className="history-overview">
            <div><span>{t('todayCompleted')}</span><strong>{summary.completedToday}</strong></div>
            <div><span>{t('filterCompleted')}</span><strong>{summary.completed}</strong></div>
          </div>
        ) : (
          <div className="queue-stages">
            {stages.map(({ key, label, count, icon }) => (
              <button
                type="button"
                key={key}
                data-stage={key}
                className="queue-stage"
                aria-label={`${label} ${count}`}
                aria-pressed={statusFilter === key}
                onClick={() => setStatusFilter(statusFilter === key ? 'all' : key)}
              >
                <span className="queue-stage-label">{icon}{label}</span>
                <strong>{count}</strong>
              </button>
            ))}
          </div>
        )}
      </div>
    </section>
  )
}
