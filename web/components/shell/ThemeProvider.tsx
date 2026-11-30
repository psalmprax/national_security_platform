'use client';

import React, { createContext, useCallback, useContext, useEffect, useState } from 'react';

export type Theme = 'dark' | 'light';

interface Ctx {
    theme: Theme;
    setTheme: (t: Theme) => void;
    watermark: boolean;
    setWatermark: (v: boolean) => void;
}

const ThemeContext = createContext<Ctx>({ theme: 'dark', setTheme: () => {}, watermark: true, setWatermark: () => {} });

function read<T extends string>(key: string, fallback: T): T {
    try {
        return (localStorage.getItem(key) as T) || fallback;
    } catch {
        return fallback;
    }
}

export function ThemeProvider({ children }: { children: React.ReactNode }) {
    const [theme, setThemeState] = useState<Theme>('dark');
    const [watermark, setWatermarkState] = useState(true);

    useEffect(() => {
        setThemeState(read<Theme>('nsp.theme', 'dark'));
        setWatermarkState(read<string>('nsp.watermark', 'on') !== 'off');
    }, []);

    useEffect(() => {
        document.documentElement.setAttribute('data-theme', theme);
    }, [theme]);

    const setTheme = useCallback((t: Theme) => {
        setThemeState(t);
        try {
            localStorage.setItem('nsp.theme', t);
        } catch {
            /* storage unavailable */
        }
    }, []);

    const setWatermark = useCallback((v: boolean) => {
        setWatermarkState(v);
        try {
            localStorage.setItem('nsp.watermark', v ? 'on' : 'off');
        } catch {
            /* storage unavailable */
        }
    }, []);

    return <ThemeContext.Provider value={{ theme, setTheme, watermark, setWatermark }}>{children}</ThemeContext.Provider>;
}

export const useTheme = () => useContext(ThemeContext);

/** Inline script that applies the saved theme before first paint (no flash). */
export const themeBootScript = `try{var t=localStorage.getItem('nsp.theme');document.documentElement.setAttribute('data-theme',t==='light'?'light':'dark')}catch(e){document.documentElement.setAttribute('data-theme','dark')}`;
