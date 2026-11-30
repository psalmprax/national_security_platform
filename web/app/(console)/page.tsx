'use client';

import { useEffect } from 'react';
import { useRouter } from 'next/navigation';
import { Lock } from 'lucide-react';
import { useAuth } from '@/lib/AuthContext';
import { defaultPathFor } from '@/lib/roles';
import { EmptyState } from '@/components/ui/feedback';

/** Sends each user to the first workspace their role allows. */
export default function Home() {
    const { currentUserRole } = useAuth();
    const router = useRouter();
    const target = defaultPathFor(currentUserRole);

    useEffect(() => {
        if (target) router.replace(target);
    }, [target, router]);

    if (target) return null;
    return (
        <EmptyState
            className="h-full"
            icon={<Lock className="h-5 w-5" />}
            title="No workspace is assigned to your role"
            description="Your account is active but has no dashboard access. Contact a security officer to have a role assigned."
        />
    );
}
