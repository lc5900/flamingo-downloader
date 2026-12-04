import { Button, Dropdown, Input, Layout, Tooltip } from 'antd'
import {
  EllipsisOutlined,
  FileSearchOutlined,
  FolderOpenOutlined,
  GlobalOutlined,
  MacCommandOutlined,
  PlusOutlined,
  ReloadOutlined,
  SearchOutlined,
  SyncOutlined,
} from '@ant-design/icons'
import type { Locale } from '../../types'

interface TopHeaderProps {
  t: (k: string) => string
  locale: Locale
  setLocale: (l: Locale) => void
  onOpenAdd: () => void
  openLogsWindow: () => void
  openImportExport: () => void
  quickToggleTheme: () => void
  refresh: () => void
  openCommandPalette: () => void
  loading: boolean
  searchText: string
  searchShortcut: string
  setSearchText: (value: string) => void
}

export function TopHeader({
  t, locale, setLocale, onOpenAdd, openLogsWindow, openImportExport, quickToggleTheme,
  refresh, openCommandPalette, loading, searchText, searchShortcut, setSearchText,
}: TopHeaderProps) {
  return (
    <Layout.Header className="header">
      <div className="header-inner">
        <Button type="primary" className="new-download" icon={<PlusOutlined />} onClick={onOpenAdd} aria-label={t('newDownload')}>
          <span>{t('newDownload')}</span>
        </Button>
        <Input
          id="global-task-search-input"
          className="header-search"
          allowClear
          value={searchText}
          onChange={(e) => setSearchText(e.target.value)}
          prefix={<SearchOutlined />}
          suffix={searchShortcut && <kbd className="header-kbd">{searchShortcut}</kbd>}
          placeholder={t('searchDownloads')}
          title={t('searchPlaceholder')}
          aria-label={t('searchDownloads')}
        />
        <div className="header-actions">
          <Tooltip title={t('refresh')}>
            <Button icon={<ReloadOutlined />} onClick={refresh} loading={loading} aria-label={t('refresh')} />
          </Tooltip>
          <Dropdown
            menu={{
              items: [
                { key: 'commands', icon: <MacCommandOutlined />, label: t('commandPalette'), onClick: openCommandPalette },
                { key: 'logs', icon: <FileSearchOutlined />, label: t('logsWindow'), onClick: openLogsWindow },
                { key: 'transfer', icon: <FolderOpenOutlined />, label: t('systemImportExport'), onClick: openImportExport },
                { type: 'divider' },
                { key: 'theme', icon: <SyncOutlined />, label: t('darkLight'), onClick: quickToggleTheme },
                {
                  key: 'language',
                  icon: <GlobalOutlined />,
                  label: t('language'),
                  children: [
                    { key: 'en-US', label: 'English', onClick: () => setLocale('en-US') },
                    { key: 'zh-CN', label: '简体中文', onClick: () => setLocale('zh-CN') },
                  ],
                },
              ],
              selectedKeys: [locale],
            }}
            trigger={['click']}
            placement="bottomRight"
          >
            <Button icon={<EllipsisOutlined />} aria-label={t('systemTools')} />
          </Dropdown>
        </div>
      </div>
    </Layout.Header>
  )
}
