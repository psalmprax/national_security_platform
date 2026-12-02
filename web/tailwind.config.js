/** @type {import('tailwindcss').Config} */

// All colours are CSS variables (RGB triplets) defined in app/globals.css, so
// the dark and light themes share one set of utility classes.
const v = (name) => `rgb(var(--${name}) / <alpha-value>)`;

module.exports = {
    content: [
        './app/**/*.{js,ts,jsx,tsx,mdx}',
        './components/**/*.{js,ts,jsx,tsx,mdx}',
        './lib/**/*.{js,ts,jsx,tsx}',
    ],
    darkMode: ['class', '[data-theme="dark"]'],
    theme: {
        extend: {
            colors: {
                canvas: v('canvas'),
                surface: v('surface'),
                raised: v('raised'),
                overlay: v('overlay'),
                line: v('line'),
                'line-strong': v('line-strong'),
                fg: v('fg'),
                'fg-muted': v('fg-muted'),
                'fg-subtle': v('fg-subtle'),
                accent: v('accent'),
                'accent-strong': v('accent-strong'),
                'accent-fg': v('accent-fg'),
                critical: v('critical'),
                urgent: v('urgent'),
                routine: v('routine'),
                success: v('success'),
                warning: v('warning'),
                danger: v('danger'),
                info: v('info'),
                'cls-unclassified': v('cls-unclassified'),
                'cls-restricted': v('cls-restricted'),
                'cls-confidential': v('cls-confidential'),
                'cls-secret': v('cls-secret'),
                'cls-topsecret': v('cls-topsecret'),
            },
            fontFamily: {
                sans: ['"Inter Variable"', 'Inter', 'ui-sans-serif', 'system-ui', 'sans-serif'],
                mono: ['"JetBrains Mono Variable"', '"JetBrains Mono"', 'ui-monospace', 'SFMono-Regular', 'monospace'],
            },
            fontSize: {
                // 12px is the floor for all text in the product.
                xs: ['0.75rem', { lineHeight: '1rem' }],
                sm: ['0.8125rem', { lineHeight: '1.25rem' }],
                base: ['0.875rem', { lineHeight: '1.375rem' }],
                md: ['0.9375rem', { lineHeight: '1.5rem' }],
                lg: ['1.0625rem', { lineHeight: '1.5rem' }],
                xl: ['1.25rem', { lineHeight: '1.75rem' }],
                '2xl': ['1.5rem', { lineHeight: '2rem' }],
                '3xl': ['1.875rem', { lineHeight: '2.25rem' }],
                '4xl': ['2.375rem', { lineHeight: '2.75rem' }],
            },
            opacity: {
                8: '0.08',
                12: '0.12',
                16: '0.16',
                35: '0.35',
                45: '0.45',
                55: '0.55',
                65: '0.65',
                85: '0.85',
            },
            borderRadius: {
                sm: '3px',
                DEFAULT: '5px',
                md: '6px',
                lg: '8px',
                xl: '12px',
            },
            boxShadow: {
                panel: '0 1px 0 0 rgb(var(--line) / 0.6), 0 1px 2px 0 rgb(0 0 0 / 0.25)',
                pop: '0 12px 32px -8px rgb(0 0 0 / 0.55), 0 0 0 1px rgb(var(--line-strong) / 1)',
            },
            keyframes: {
                'pulse-ring': {
                    '0%': { transform: 'scale(0.8)', opacity: '0.7' },
                    '100%': { transform: 'scale(2.4)', opacity: '0' },
                },
                'fade-in': {
                    from: { opacity: '0' },
                    to: { opacity: '1' },
                },
                'slide-in-right': {
                    from: { transform: 'translateX(16px)', opacity: '0' },
                    to: { transform: 'translateX(0)', opacity: '1' },
                },
                'scale-in': {
                    from: { transform: 'scale(0.98)', opacity: '0' },
                    to: { transform: 'scale(1)', opacity: '1' },
                },
                shimmer: {
                    from: { backgroundPosition: '200% 0' },
                    to: { backgroundPosition: '-200% 0' },
                },
            },
            animation: {
                'pulse-ring': 'pulse-ring 1.8s cubic-bezier(0.2, 0.6, 0.4, 1) infinite',
                'fade-in': 'fade-in 150ms ease-out',
                'slide-in-right': 'slide-in-right 180ms ease-out',
                'scale-in': 'scale-in 150ms ease-out',
                shimmer: 'shimmer 1.6s linear infinite',
            },
        },
    },
    plugins: [],
};
