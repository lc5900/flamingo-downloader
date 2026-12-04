import { theme, type ThemeConfig } from 'antd'
import { useSyncExternalStore } from 'react'

const darkQuery = '(prefers-color-scheme: dark)'

function subscribeToSystemAppearance(onChange: () => void) {
  const query = window.matchMedia(darkQuery)
  query.addEventListener('change', onChange)
  return () => query.removeEventListener('change', onChange)
}

function getSystemDark() {
  return window.matchMedia(darkQuery).matches
}

export function useSystemDark() {
  return useSyncExternalStore(subscribeToSystemAppearance, getSystemDark)
}

export function desktopTheme(dark: boolean): ThemeConfig {
  return {
    algorithm: dark ? theme.darkAlgorithm : theme.defaultAlgorithm,
    token: {
      fontFamily: 'var(--font-ui)',
      borderRadius: 9,
      fontSize: 14,
      controlHeight: 34,
      controlHeightSM: 28,
      colorPrimary: '#a92654',
      colorLink: dark ? '#ffa8c4' : '#a92654',
      colorText: dark ? '#f2eef8' : '#211e30',
      colorTextSecondary: dark ? '#c1b9cf' : '#5e576e',
      colorTextPlaceholder: dark ? '#aaa1ba' : '#655e74',
      colorBgBase: dark ? '#16141f' : '#fff',
      colorBgLayout: dark ? '#16141f' : '#f4f3f8',
      colorBgContainer: dark ? '#201d2b' : '#fff',
      colorBgElevated: dark ? '#282434' : '#fff',
      colorBorder: dark ? '#50495f' : '#d5d0df',
      colorBorderSecondary: dark ? '#3c354c' : '#e5e0ed',
      colorBgMask: 'rgba(19, 14, 28, 0.52)',
    },
    components: {
      Button: { primaryShadow: 'none', defaultShadow: 'none', defaultBg: 'transparent' },
      Card: { headerHeight: 58, headerFontSize: 19, bodyPadding: 20 },
      Table: {
        headerBg: dark ? '#272333' : '#f7f5fa',
        headerColor: dark ? '#c1b9cf' : '#5e576e',
        borderColor: dark ? '#3c354c' : '#ebe7f0',
        cellPaddingBlockSM: 9,
        cellPaddingInlineSM: 10,
      },
    },
  }
}
