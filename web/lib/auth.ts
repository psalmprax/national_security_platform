import { jwtVerify } from 'jose';

export interface Session {
    user: string;
    role: string;
    clearance: string;
    exp: number;
}

/**
 * Verifies the session JWT at the edge. Fails closed: without JWT_SECRET no
 * session is accepted (there is deliberately no built-in fallback secret).
 */
export async function verifySession(token: string): Promise<Session | null> {
    if (!token) return null;
    const secret = process.env.JWT_SECRET;
    if (!secret) {
        console.error('JWT_SECRET is not set for the web dashboard; refusing all sessions.');
        return null;
    }
    try {
        const { payload } = await jwtVerify(token, new TextEncoder().encode(secret), { algorithms: ['HS256'] });
        return {
            user: (payload.user_id as string) || 'unknown',
            role: (payload.role as string) || 'GUEST',
            clearance: (payload.clearance_level as string) || 'UNCLASSIFIED',
            exp: payload.exp || 0,
        };
    } catch {
        return null;
    }
}
