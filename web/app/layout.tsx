import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';
import './globals.css';
import type { Metadata, Viewport } from 'next';
import React from 'react';
import { Providers } from './providers';

const themeBootScript = `try{var t=localStorage.getItem('nsp.theme');document.documentElement.setAttribute('data-theme',t==='light'?'light':'dark')}catch(e){document.documentElement.setAttribute('data-theme','dark')}`;

export const metadata: Metadata = {
    title: {
        default: 'National Security Platform',
        template: '%s · National Security Platform',
    },
    description: 'Situational awareness and incident coordination for national security agencies.',
    icons: { icon: '/favicon.ico' },
    robots: { index: false, follow: false },
};

export const viewport: Viewport = {
    themeColor: '#090C11',
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
    return (
        <html lang="en-GB" data-theme="dark" suppressHydrationWarning>
            <head>
                <script dangerouslySetInnerHTML={{ __html: themeBootScript }} />
            </head>
            <body>
                <Providers>{children}</Providers>
            </body>
        </html>
    );
}
