'use client';

import React, { useState } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { Toaster } from 'sonner';
import { AuthProvider } from '@/lib/AuthContext';
import { createQueryClient } from '@/lib/queries';
import { DeploymentEffects } from '@/lib/deployment';
import { ThemeProvider, useTheme } from '@/components/shell/ThemeProvider';

function ThemedToaster() {
    const { theme } = useTheme();
    return (
        <Toaster
            theme={theme}
            position="bottom-right"
            closeButton
            toastOptions={{
                classNames: {
                    toast: '!bg-overlay !border-line-strong !text-fg !rounded-md !shadow-pop',
                    description: '!text-fg-muted',
                },
            }}
        />
    );
}

export function Providers({ children }: { children: React.ReactNode }) {
    const [client] = useState(createQueryClient);

    return (
        <QueryClientProvider client={client}>
            <ThemeProvider>
                <DeploymentEffects />
                <AuthProvider>{children}</AuthProvider>
                <ThemedToaster />
            </ThemeProvider>
        </QueryClientProvider>
    );
}
