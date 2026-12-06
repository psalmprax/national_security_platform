import Link from 'next/link';
import { BrandMark } from '@/components/shell/Brand';

export default function NotFound() {
    return (
        <div className="flex h-screen flex-col items-center justify-center gap-4 bg-canvas px-6 text-center">
            <BrandMark className="h-10 w-10" />
            <div>
                <h1 className="text-xl font-semibold text-fg">Page not found</h1>
                <p className="mt-1 text-sm text-fg-muted">The address may be mistyped, or the page has moved.</p>
            </div>
            <Link href="/" className="text-sm font-medium text-accent hover:underline">
                Go to my workspace
            </Link>
        </div>
    );
}
