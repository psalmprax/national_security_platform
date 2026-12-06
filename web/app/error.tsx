'use client';

import { useEffect } from 'react';
import { AlertTriangle } from 'lucide-react';
import { Button } from '@/components/ui/button';

export default function GlobalError({ error, reset }: { error: Error & { digest?: string }; reset: () => void }) {
    useEffect(() => {
        console.error(error);
    }, [error]);
    return (
        <div className="flex h-full min-h-[60vh] flex-col items-center justify-center gap-4 px-6 text-center">
            <span className="flex h-10 w-10 items-center justify-center rounded-md border border-line bg-raised text-warning">
                <AlertTriangle className="h-5 w-5" />
            </span>
            <div>
                <h1 className="text-lg font-semibold text-fg">Something went wrong on this screen</h1>
                <p className="mt-1 text-sm text-fg-muted">The rest of the platform is unaffected. Try again, or reload the page.</p>
                {error.digest && <p className="mt-2 font-mono text-xs text-fg-subtle">Reference {error.digest}</p>}
            </div>
            <Button variant="secondary" onClick={reset}>
                Try again
            </Button>
        </div>
    );
}
