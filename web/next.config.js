const path = require('path');

// The API may live on another origin (NEXT_PUBLIC_API_URL); the browser may
// only call it if the content security policy names it.
const API_ORIGIN = (() => {
    try {
        return process.env.NEXT_PUBLIC_API_URL ? ' ' + new URL(process.env.NEXT_PUBLIC_API_URL).origin : '';
    } catch {
        return '';
    }
})();

// Self-hosted map tiles on another origin than the dashboard's
// (NEXT_PUBLIC_TILES_ORIGIN, e.g. https://tiles.gov.example); tiles under
// the dashboard's own /tiles need nothing.
const TILES_ORIGIN = (() => {
    try {
        return process.env.NEXT_PUBLIC_TILES_ORIGIN ? ' ' + new URL(process.env.NEXT_PUBLIC_TILES_ORIGIN).origin : '';
    } catch {
        return '';
    }
})();

/** @type {import('next').NextConfig} */
const nextConfig = {
    reactStrictMode: true,
    // The repo root has its own lockfile; pin tracing to this app.
    outputFileTracingRoot: path.join(__dirname),
    images: {
        unoptimized: true,
    },
    async headers() {
        return [
            {
                source: '/(.*)',
                headers: [
                    {
                        key: 'Content-Security-Policy',
                        value: "default-src 'self'; script-src 'self' 'unsafe-eval' 'unsafe-inline' https://api.mapbox.com; style-src 'self' 'unsafe-inline' https://api.mapbox.com; img-src 'self' blob: data: https://api.mapbox.com" + TILES_ORIGIN + "; font-src 'self'; connect-src 'self'" + API_ORIGIN + TILES_ORIGIN + " http://localhost:8000 http://127.0.0.1:8000 http://localhost:8002 http://127.0.0.1:8002 https://*.mapbox.com https://events.mapbox.com http://130.61.26.105:8086 https://130.61.26.105:8443; worker-src 'self' blob:; child-src 'self' blob:; frame-src 'self' blob:; frame-ancestors 'self';",
                    },
                    {
                        key: 'X-Content-Type-Options',
                        value: 'nosniff',
                    },
                    {
                        key: 'X-Frame-Options',
                        value: 'SAMEORIGIN',
                    },
                    {
                        key: 'X-XSS-Protection',
                        value: '1; mode=block',
                    },
                    {
                        key: 'Referrer-Policy',
                        value: 'strict-origin-when-cross-origin',
                    },
                    {
                        key: 'Permissions-Policy',
                        value: 'camera=(), microphone=(), geolocation=(self)',
                    },
                ],
            },
        ]
    },
}

module.exports = nextConfig
