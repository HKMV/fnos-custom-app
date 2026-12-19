import { defineConfig, presetUno, transformerDirectives } from 'unocss'

export default defineConfig({
  presets: [presetUno()],
  transformers: [transformerDirectives()],
  theme: {
    colors: {
      bg: 'var(--ci-bg)',
      card: 'var(--ci-card)',
      line: 'var(--ci-border)',
      line2: 'var(--ci-border-strong)',
      fg: 'var(--ci-text)',
      fg2: 'var(--ci-text-2)',
      fg3: 'var(--ci-text-3)',
      primary: 'var(--ci-primary)',
      soft: 'var(--ci-primary-soft)',
      danger: 'var(--ci-danger)',
      warn: 'var(--ci-warn)',
      ok: 'var(--ci-ok)',
    },
    fontFamily: {
      sans: '-apple-system, BlinkMacSystemFont, "Helvetica Neue", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "微软雅黑", Arial, sans-serif',
    },
  },
})
