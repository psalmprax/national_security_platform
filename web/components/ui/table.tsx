'use client';

import React from 'react';
import { cn } from '@/lib/cn';

export interface Column<T> {
    key: string;
    header: React.ReactNode;
    cell: (row: T) => React.ReactNode;
    className?: string;
    headerClassName?: string;
    align?: 'left' | 'right' | 'center';
    width?: string;
}

/**
 * Dense data table with a sticky header, keyboard-selectable rows and
 * built-in loading and empty states.
 */
export function DataTable<T>({
    columns,
    rows,
    getRowId,
    onRowClick,
    selectedId,
    loading,
    empty,
    className,
    rowClassName,
}: {
    columns: Column<T>[];
    rows: T[];
    getRowId: (row: T) => string;
    onRowClick?: (row: T) => void;
    selectedId?: string | null;
    loading?: boolean;
    empty?: React.ReactNode;
    className?: string;
    rowClassName?: (row: T) => string | undefined;
}) {
    const align = (a?: 'left' | 'right' | 'center') => (a === 'right' ? 'text-right' : a === 'center' ? 'text-center' : 'text-left');

    return (
        <div className={cn('min-h-0 overflow-auto', className)}>
            <table className="w-full border-separate border-spacing-0 text-sm">
                <thead className="sticky top-0 z-[1] bg-surface">
                    <tr>
                        {columns.map((c) => (
                            <th
                                key={c.key}
                                scope="col"
                                style={c.width ? { width: c.width } : undefined}
                                className={cn(
                                    'h-9 whitespace-nowrap border-b border-line px-3 text-xs font-medium text-fg-subtle',
                                    align(c.align),
                                    c.headerClassName
                                )}
                            >
                                {c.header}
                            </th>
                        ))}
                    </tr>
                </thead>
                <tbody>
                    {loading &&
                        rows.length === 0 &&
                        Array.from({ length: 6 }).map((_, i) => (
                            <tr key={`sk-${i}`}>
                                {columns.map((c) => (
                                    <td key={c.key} className="h-11 border-b border-line px-3">
                                        <div className="skeleton h-3.5 w-3/4" />
                                    </td>
                                ))}
                            </tr>
                        ))}
                    {rows.map((row) => {
                        const id = getRowId(row);
                        const selected = selectedId === id;
                        return (
                            <tr
                                key={id}
                                onClick={onRowClick ? () => onRowClick(row) : undefined}
                                onKeyDown={
                                    onRowClick
                                        ? (e) => {
                                              if (e.key === 'Enter' || e.key === ' ') {
                                                  e.preventDefault();
                                                  onRowClick(row);
                                              }
                                          }
                                        : undefined
                                }
                                tabIndex={onRowClick ? 0 : undefined}
                                aria-selected={onRowClick ? selected : undefined}
                                className={cn(
                                    'group transition-colors',
                                    onRowClick && 'cursor-pointer hover:bg-raised focus-visible:bg-raised focus-visible:outline-none',
                                    selected && 'bg-accent/8 hover:bg-accent/8',
                                    rowClassName?.(row)
                                )}
                            >
                                {columns.map((c, i) => (
                                    <td
                                        key={c.key}
                                        className={cn(
                                            'h-11 whitespace-nowrap border-b border-line px-3 text-fg',
                                            align(c.align),
                                            i === 0 && selected && 'shadow-[inset_2px_0_0_rgb(var(--accent))]',
                                            c.className
                                        )}
                                    >
                                        {c.cell(row)}
                                    </td>
                                ))}
                            </tr>
                        );
                    })}
                </tbody>
            </table>
            {!loading && rows.length === 0 && <div className="py-2">{empty}</div>}
        </div>
    );
}
