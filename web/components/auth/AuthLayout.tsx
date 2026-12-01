import React from 'react';
import { FileLock2, Fingerprint, ShieldCheck } from 'lucide-react';
import { BrandLockup } from '@/components/shell/Brand';
import { NationalMap } from '@/components/maps/NationalMap';

/** Split layout shared by sign-in and request-access. */
export function AuthLayout({ children }: { children: React.ReactNode }) {
    return (
        <div className="flex min-h-screen flex-col bg-canvas">
            <div className="flex h-6 flex-none items-center justify-center bg-cls-unclassified text-xs font-semibold uppercase tracking-[0.12em] text-white">
                Official · Authorised use only · Activity is logged
            </div>
            <div className="grid min-h-0 flex-1 lg:grid-cols-[1.15fr_1fr]">
                <aside className="relative hidden flex-col justify-between overflow-hidden border-r border-line bg-surface p-10 lg:flex">
                    <div className="bg-grid absolute inset-0 opacity-60" aria-hidden />
                    <div className="relative">
                        <BrandLockup />
                    </div>

                    <div className="relative mx-auto w-full max-w-[560px]">
                        <NationalMap points={[]} legend={false} showAreas={false} className="h-[42vh] min-h-[240px] w-full opacity-90" />
                    </div>

                    <div className="relative max-w-lg">
                        <h1 className="text-3xl font-semibold tracking-tight text-fg">One national picture, shared by every agency.</h1>
                        <p className="mt-3 text-md text-fg-muted">
                            Reports from traditional rulers and the public are triaged, verified and routed to the agencies that respond — with
                            every action recorded.
                        </p>
                        <ul className="mt-8 grid grid-cols-1 gap-3 text-sm text-fg-muted xl:grid-cols-3">
                            <li className="flex items-start gap-2">
                                <ShieldCheck className="mt-0.5 h-4 w-4 flex-none text-accent" />
                                Role-based access with five clearance levels
                            </li>
                            <li className="flex items-start gap-2">
                                <FileLock2 className="mt-0.5 h-4 w-4 flex-none text-accent" />
                                Report content encrypted at rest (AES-256-GCM)
                            </li>
                            <li className="flex items-start gap-2">
                                <Fingerprint className="mt-0.5 h-4 w-4 flex-none text-accent" />
                                Hash-chained evidence and audit ledger
                            </li>
                        </ul>
                    </div>
                </aside>

                <main className="flex items-center justify-center px-6 py-12">
                    <div className="w-full max-w-[400px]">
                        <div className="mb-8 lg:hidden">
                            <BrandLockup />
                        </div>
                        {children}
                    </div>
                </main>
            </div>
        </div>
    );
}
