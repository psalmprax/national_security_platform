import { NextResponse } from 'next/server';
import type { NextRequest } from 'next/server';
import { verifySession, Session } from './lib/auth';
import { canAccess, defaultPathFor, sectionForPath } from './lib/roles';

type AccessStatus = 'authenticated' | 'public_access' | 'redirect_login' | 'redirect_home' | 'forbidden_section';

/** Structured access log (stderr so it is not buffered in `docker logs`). */
function logAccess(req: NextRequest, status: AccessStatus, session?: Session | null) {
    console.error(
        JSON.stringify({
            timestamp: new Date().toISOString(),
            ip: req.headers.get('x-forwarded-for') || 'unknown',
            method: req.method,
            path: req.nextUrl.pathname,
            status,
            user_id: session?.user || 'anonymous',
            role: session?.role || 'guest',
            user_agent: req.headers.get('user-agent') || 'unknown',
        })
    );
}

const PUBLIC_PATHS = new Set(['/login', '/request-access']);

export async function middleware(request: NextRequest) {
    const { pathname } = request.nextUrl;
    const session = await verifySession(request.cookies.get('auth_token')?.value || '');
    const isPublic = PUBLIC_PATHS.has(pathname);

    if (!session) {
        if (isPublic) return NextResponse.next();
        logAccess(request, 'redirect_login', null);
        const url = new URL('/login', request.url);
        if (pathname !== '/') url.searchParams.set('next', pathname);
        return NextResponse.redirect(url);
    }

    // Signed-in users never see the sign-in pages.
    if (isPublic) {
        return NextResponse.redirect(new URL('/', request.url));
    }

    const home = defaultPathFor(session.role);

    if (pathname === '/') {
        if (!home) {
            logAccess(request, 'redirect_login', session);
            return NextResponse.redirect(new URL('/login?reason=no_access', request.url));
        }
        return NextResponse.redirect(new URL(home, request.url));
    }

    // Section guard: the API enforces access too, this keeps people out of screens they cannot use.
    const section = sectionForPath(pathname);
    if (section && !canAccess(session.role, section)) {
        logAccess(request, 'forbidden_section', session);
        return NextResponse.redirect(new URL(home || '/login', request.url));
    }

    logAccess(request, 'authenticated', session);
    const response = NextResponse.next();
    response.headers.set('X-Security-Status', 'Authenticated');
    return response;
}

export const config = {
    matcher: [
        // Everything except API routes, Next internals and static files.
        '/((?!api|health|_next/static|_next/image|favicon.ico|manifest.json|sw.js|robots.txt|.*\\.(?:svg|png|jpg|jpeg|gif|webp|ico|js|css|woff2|woff|ttf|otf|mp4|webm|json)).*)',
    ],
};
