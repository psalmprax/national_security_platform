import { NextResponse } from 'next/server';
import type { NextRequest } from 'next/server';
import { verifySession, Session } from './lib/auth';

type AccessStatus = 'authenticated' | 'redirect_login';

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

    // Which workspaces a role may open is stored in the database (roles can be
    // created and edited at runtime), so section access is decided by the API
    // and the app shell from the user's permissions, not here by role name.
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
