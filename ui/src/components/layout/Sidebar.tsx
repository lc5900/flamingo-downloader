import { Layout, Tooltip } from 'antd'
import {
  CompassOutlined,
  DownloadOutlined,
  FileDoneOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
} from '@ant-design/icons'
import type { BrowserBridgeStatus, SectionKey } from '../../types'
import flamingoIcon from '../../../../src-tauri/icons/icon.png'

interface SidebarProps {
  siderCollapsed: boolean
  settingsOpen: boolean
  section: SectionKey
  activeCount: number
  completedCount: number
  t: (k: string) => string
  navigateToSection: (s: SectionKey) => void
  openSettings: () => void
  toggleSidebar: () => void
  bridgeStatus: BrowserBridgeStatus | null
}

export function Sidebar({
  siderCollapsed, settingsOpen, section, activeCount, completedCount, t,
  navigateToSection, openSettings, toggleSidebar, bridgeStatus,
}: SidebarProps) {
  const bridgeLabel = bridgeStatus ? t(bridgeStatus.connected ? 'bridgeConnected' : 'bridgeDisconnected') : '—'
  const items = [
    { key: 'downloading', label: t('navDownloading'), icon: <DownloadOutlined />, count: activeCount },
    { key: 'downloaded', label: t('navDownloaded'), icon: <FileDoneOutlined />, count: completedCount },
    { key: 'media_discovery', label: t('mediaDiscovery'), icon: <CompassOutlined /> },
    { key: 'rules', label: t('rules'), icon: <SafetyCertificateOutlined /> },
    { key: 'settings', label: t('settings'), icon: <SettingOutlined /> },
  ] as const

  return (
    <Layout.Sider width={208} collapsedWidth={64} collapsed={siderCollapsed} trigger={null} className="side">
      <div className="brand">
        <img className="brand-icon" src={flamingoIcon} alt="" />
        <span className="brand-copy"><strong>Flamingo</strong><small>Downloader</small></span>
      </div>
      <nav className="side-nav" aria-label={t('workspaceNavigation')}>
        {items.map(({ key, label, icon, ...item }) => {
          const selected = key === 'settings' ? settingsOpen : !settingsOpen && section === key
          return (
            <Tooltip key={key} title={label} placement="right" trigger={['hover', 'focus']}>
              <button
                type="button"
                className="side-nav-item"
                aria-label={label}
                aria-current={selected ? 'page' : undefined}
                onClick={() => key === 'settings' ? openSettings() : navigateToSection(key)}
              >
                {icon}
                <span className="side-nav-label">{label}</span>
                {'count' in item && <span className="side-nav-count">{item.count}</span>}
              </button>
            </Tooltip>
          )
        })}
      </nav>
      <div className="side-footer">
        <div className="bridge-status" title={bridgeStatus?.endpoint || bridgeLabel} aria-label={`${t('bridgeStatus')} · ${bridgeLabel}`}>
          <span className="bridge-dot" data-connected={bridgeStatus?.connected || undefined} />
          <span className="bridge-copy"><strong>{t('bridgeStatus')}</strong><small>{bridgeLabel}</small></span>
        </div>
        <Tooltip title={t(siderCollapsed ? 'expandSidebar' : 'collapseSidebar')}>
          <button
            type="button"
            className="side-collapse-btn"
            aria-label={t(siderCollapsed ? 'expandSidebar' : 'collapseSidebar')}
            aria-expanded={!siderCollapsed}
            onClick={toggleSidebar}
          >
            {siderCollapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
          </button>
        </Tooltip>
      </div>
    </Layout.Sider>
  )
}
