import React from 'react';
import { ChevronDown, Search } from 'lucide-react';
import { cn } from '@/lib/cn';

const CONTROL =
    'w-full rounded border border-line-strong bg-canvas text-sm text-fg placeholder:text-fg-subtle ' +
    'transition-colors hover:border-fg-subtle/60 focus:border-accent focus:outline-none focus:ring-2 focus:ring-accent/25 ' +
    'disabled:cursor-not-allowed disabled:opacity-60';

export const Input = React.forwardRef<HTMLInputElement, React.InputHTMLAttributes<HTMLInputElement>>(function Input(
    { className, ...rest },
    ref
) {
    return <input ref={ref} className={cn(CONTROL, 'h-9 px-3', className)} {...rest} />;
});

export const Textarea = React.forwardRef<HTMLTextAreaElement, React.TextareaHTMLAttributes<HTMLTextAreaElement>>(
    function Textarea({ className, ...rest }, ref) {
        return <textarea ref={ref} className={cn(CONTROL, 'min-h-[88px] px-3 py-2', className)} {...rest} />;
    }
);

export const Select = React.forwardRef<HTMLSelectElement, React.SelectHTMLAttributes<HTMLSelectElement>>(function Select(
    { className, children, ...rest },
    ref
) {
    // A list box (several choices, or several rows shown) is as tall as its
    // rows and has no drop-down arrow.
    const listBox = !!rest.multiple || (rest.size ?? 1) > 1;
    return (
        <div className={cn('relative', className)}>
            <select ref={ref} className={cn(CONTROL, listBox ? 'h-auto px-1 py-1' : 'h-9 appearance-none pl-3 pr-8')} {...rest}>
                {children}
            </select>
            {!listBox && (
                <ChevronDown className="pointer-events-none absolute right-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-fg-subtle" aria-hidden />
            )}
        </div>
    );
});

export function SearchInput({
    value,
    onChange,
    placeholder = 'Search…',
    className,
}: {
    value: string;
    onChange: (v: string) => void;
    placeholder?: string;
    className?: string;
}) {
    return (
        <div className={cn('relative', className)}>
            <Search className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-fg-subtle" aria-hidden />
            <input
                type="search"
                value={value}
                onChange={(e) => onChange(e.target.value)}
                placeholder={placeholder}
                aria-label={placeholder}
                className={cn(CONTROL, 'h-8 pl-8 pr-3')}
            />
        </div>
    );
}

export function FormField({
    label,
    htmlFor,
    hint,
    error,
    required,
    children,
    className,
}: {
    label: string;
    htmlFor?: string;
    hint?: React.ReactNode;
    error?: React.ReactNode;
    required?: boolean;
    children: React.ReactNode;
    className?: string;
}) {
    return (
        <div className={cn('space-y-1.5', className)}>
            <label htmlFor={htmlFor} className="block text-sm font-medium text-fg">
                {label}
                {required && <span className="ml-0.5 text-critical">*</span>}
            </label>
            {children}
            {error ? <p className="text-xs text-critical">{error}</p> : hint ? <p className="text-xs text-fg-subtle">{hint}</p> : null}
        </div>
    );
}
