import React from 'react';
import { cn } from '@/lib/cn';

/**
 * Standard page frame: a header band (title, actions, optional tabs) above a
 * body that either scrolls or fills the remaining height (for maps/tables).
 */
export function Workspace({
    header,
    tabs,
    children,
    fill,
    className,
}: {
    header?: React.ReactNode;
    tabs?: React.ReactNode;
    children: React.ReactNode;
    /** Body fills the viewport instead of scrolling (maps, split views). */
    fill?: boolean;
    className?: string;
}) {
    return (
        <div className="flex h-full min-h-0 flex-col">
            {(header || tabs) && (
                <div className="flex-none bg-canvas px-6 pt-5">
                    {header}
                    {tabs && <div className={cn(header ? 'mt-4' : '')}>{tabs}</div>}
                </div>
            )}
            <div className={cn('min-h-0 flex-1', fill ? 'flex flex-col overflow-hidden' : 'overflow-y-auto', className)}>{children}</div>
        </div>
    );
}
