'use client';

import React, { useEffect, useState } from 'react';
import { usePathname, useRouter } from 'next/navigation';
import { Lock } from 'lucide-react';
import { useAuth } from '@/lib/AuthContext';
import { canAccess, defaultPathFor, sectionForPath, sectionsFor } from '@/lib/roles';
import { Button } from '@/components/ui/button';
import { EmptyState } from '@/components/ui/feedback';
import { BrandMark } from './Brand';
import { ClassificationBanner, IdleTimeout, Watermark } from './Chrome';
import { CommandPalette } from './CommandPalette';
import { LiveFeedProvider } from './LiveFeed';
import { Sidebar } from './Sidebar';
import { TopBar } from './TopBar';

export function AppShell({ children }: { children: React.ReactNode }) {
    const { user, isLoading, currentUserRole } = useAuth();
    const router = useRouter();
    const pathname = usePathname() ?? '';
    const [collapsed, setCollapsed] = useState(false);
    const [paletteOpen, setPaletteOpen] = useState(false);

    useEffect(() => {
        try {
            setCollapsed(localStorage.getItem('nsp.sidebar') === 'collapsed');
        } catch {
            /* ignore */
        }
    }, []);

    useEffect(() => {
        if (!isLoading && !user) router.replace('/login');
    }, [isLoading, user, router]);

    useEffect(() => {
        const onKey = (e: KeyboardEvent) => {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
                e.preventDefault();
                setPaletteOpen((o) => !o);
            }
        };
        window.addEventListener('keydown', onKey);
        return () => window.removeEventListener('keydown', onKey);
    }, []);

    if (isLoading || !user) {
        return (
            <div className="flex h-screen flex-col items-center justify-center gap-4 bg-canvas">
                <BrandMark className="h-10 w-10" />
                <div className="text-sm text-fg-muted">Verifying session…</div>
            </div>
        );
    }

    const toggle = () => {
        setCollapsed((c) => {
            try {
                localStorage.setItem('nsp.sidebar', c ? 'expanded' : 'collapsed');
            } catch {
                /* ignore */
            }
            return !c;
        });
    };

    const section = sectionForPath(pathname);
    const allowed = section === null || canAccess(currentUserRole, section);
    const hasAnySection = sectionsFor(currentUserRole).length > 0;

    return (
        <LiveFeedProvider enabled={hasAnySection}>
            <div className="flex h-screen flex-col overflow-hidden bg-canvas">
                <ClassificationBanner />
                <div className="flex min-h-0 flex-1">
                    <Sidebar collapsed={collapsed} onToggle={toggle} />
                    <div className="flex min-w-0 flex-1 flex-col">
                        <TopBar onOpenSearch={() => setPaletteOpen(true)} />
                        <main className="relative min-h-0 flex-1 overflow-hidden">
                            {allowed ? (
                                children
                            ) : (
                                <EmptyState
                                    className="h-full"
                                    icon={<Lock className="h-5 w-5" />}
                                    title="This section is outside your access"
                                    description="Your role does not include this area. If you need it for your duties, ask a security officer to review your access."
                                    action={
                                        defaultPathFor(currentUserRole) ? (
                                            <Button variant="secondary" onClick={() => router.push(defaultPathFor(currentUserRole)!)}>
                                                Go to my workspace
                                            </Button>
                                        ) : undefined
                                    }
                                />
                            )}
                            <Watermark />
                        </main>
                    </div>
                </div>
            </div>
            <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} />
            <IdleTimeout />
        </LiveFeedProvider>
    );
}
