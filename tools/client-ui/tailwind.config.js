/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}'],
  theme: {
    extend: {
      colors: {
        xelion: {
          bg: 'rgba(13, 17, 26, 0.92)',
          panel: 'rgba(20, 26, 38, 0.95)',
          border: '#c8a45c',
          gold: '#e6c373',
          accent: '#3b82f6',
        },
      },
    },
  },
  plugins: [],
}
