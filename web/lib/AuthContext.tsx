'use client';

import React, { createContext, useCallback, useContext, useEffect, useState, ReactNode } from 'react';
import { usePathname, useRouter } from 'next/navigation';
import { useQueryClient } from '@tanstack/react-query';
import { apiFetch } from './api';
import { normalizeRole } from './roles';

export interface User {
    id: string;
    phone_number: string;
    full_name: string;
    email?: string;
    role: string;
    clearance_level: string;
    nin_verified: boolean;
    biometric_enrolled: boolean;
    status: string;
    created_at: string;
    updated_at: string;
    /** Role the current session token carries (what the API enforces). */
    session_role?: string;
    /** Permissions of the session's role, from the API. */
    permissions?: string[];
}

interface AuthContextType {
    user: User | null;
    isLoading: boolean;
    /** Load the new session, then go to `next` (internal paths only) or the user's workspace. */
    login: (next?: string | null) => Promise<void>;
    logout: () => Promise<void>;
    checkAuth: () => Promise<void>;
    isAuthenticated: boolean;
    /** Canonical role, e.g. TACTICAL_COMMAND */
    currentUserRole: string | undefined;
    /** Permissions held by this session (drives what the UI offers). */
    permissions: string[];
}

const AuthContext = createContext<AuthContextType | undefined>(undefined);

export function AuthProvider({ children }: { children: ReactNode }) {
    const [user, setUser] = useState<User | null>(null);
    const [isLoading, setIsLoading] = useState(true);
    const router = useRouter();
    const queryClient = useQueryClient();
    const pathname = usePathname() ?? '';
    const onPublicPage = pathname === '/login' || pathname === '/request-access';

    const clearSessionCache = useCallback(async () => {
        await queryClient.cancelQueries();
        queryClient.clear();
    }, [queryClient]);

    const fetchUserInfo = useCallback(async () => {
        try {
            await clearSessionCache();
            // The HttpOnly auth_token cookie is sent automatically.
            const response = await apiFetch('/api/v1/auth/me');
            if (response.ok) {
                const data = await response.json();
                setUser(
                    data
                        ? {
                              ...data,
                              role: normalizeRole(data.session_role || data.role),
                              permissions: Array.isArray(data.permissions) ? data.permissions : [],
                              clearance_level: normalizeRole(data.clearance_level) || 'UNCLASSIFIED',
                          }
                        : null
                );
            } else {
                setUser(null);
            }
        } catch {
            setUser(null);
        } finally {
            setIsLoading(false);
        }
    }, [clearSessionCache]);

    useEffect(() => {
        // Sign-in pages have no session to load.
        if (onPublicPage) setIsLoading(false);
        else fetchUserInfo();
    }, [fetchUserInfo, onPublicPage]);

    const login = useCallback(async (next?: string | null) => {
        await fetchUserInfo();
        const safe = next && next.startsWith('/') && !next.startsWith('//') && !next.startsWith('/login') ? next : '/';
        router.replace(safe);
        router.refresh();
    }, [fetchUserInfo, router]);

    const logout = useCallback(async () => {
        await clearSessionCache();
        try {
            await apiFetch('/api/v1/auth/logout', { method: 'POST' });
        } finally {
            setUser(null);
            router.replace('/login');
            router.refresh();
        }
    }, [clearSessionCache, router]);

    return (
        <AuthContext.Provider
            value={{
                user,
                isLoading,
                login,
                logout,
                checkAuth: fetchUserInfo,
                isAuthenticated: !!user,
                currentUserRole: user?.role,
                permissions: user?.permissions ?? [],
            }}
        >
            {children}
        </AuthContext.Provider>
    );
}

export function useAuth() {
    const context = useContext(AuthContext);
    if (context === undefined) {
        throw new Error('useAuth must be used within an AuthProvider');
    }
    return context;
}
