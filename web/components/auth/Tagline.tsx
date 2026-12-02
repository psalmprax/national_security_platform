'use client';

import { useDeployment } from '@/lib/deployment';

/** Who reports into the platform, as this deployment is set up. */
export function Tagline() {
    const rulers = useDeployment().data?.traditional_rulers;
    return (
        <p className="mt-3 text-md text-fg-muted">
            Reports from {rulers ? 'traditional rulers, ' : ''}the public and field sensors are triaged, verified and routed to the agencies that
            respond — with every action recorded.
        </p>
    );
}
