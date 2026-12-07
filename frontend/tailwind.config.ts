import type { Config } from 'tailwindcss';

export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      colors: {
        canvas: '#0a0a0a',
        card: '#191919',
        surface: '#1a1c20',
        hairline: '#212327',
        txtPrimary: '#ffffff',
        txtSecondary: '#dadbdf',
        txtMuted: '#7d8187',
        accentOrange: '#ff7a17',
        accentPurple: '#7c3aed',
        accentTwilight: '#c4b5fd',
        accentBlue: '#a0c3ec',
      },
      fontFamily: {
        sans: ['Inter', '-apple-system', 'BlinkMacSystemFont', 'Segoe UI', 'Roboto', 'sans-serif'],
        mono: ['Geist Mono', 'JetBrains Mono', 'ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
      },
      borderRadius: {
        card: '8px',
      },
    },
  },
  plugins: [],
} satisfies Config;
