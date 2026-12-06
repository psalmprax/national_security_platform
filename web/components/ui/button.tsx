import React from 'react';
import { Loader2 } from 'lucide-react';
import { cn } from '@/lib/cn';

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'outline';
type Size = 'sm' | 'md' | 'lg' | 'icon' | 'icon-sm';

const VARIANTS: Record<Variant, string> = {
    primary: 'bg-accent text-accent-fg hover:bg-accent-strong font-semibold',
    secondary: 'bg-raised text-fg border border-line-strong hover:bg-overlay',
    outline: 'border border-line-strong text-fg hover:bg-raised',
    ghost: 'text-fg-muted hover:text-fg hover:bg-raised',
    danger: 'bg-critical/12 text-critical border border-critical/35 hover:bg-critical/20',
};

const SIZES: Record<Size, string> = {
    sm: 'h-7 px-2.5 text-sm gap-1.5',
    md: 'h-8 px-3 text-sm gap-2',
    lg: 'h-10 px-4 text-base gap-2',
    icon: 'h-8 w-8 justify-center',
    'icon-sm': 'h-7 w-7 justify-center',
};

export interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
    variant?: Variant;
    size?: Size;
    loading?: boolean;
    icon?: React.ReactNode;
}

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(function Button(
    { variant = 'secondary', size = 'md', loading, icon, className, children, disabled, type = 'button', ...rest },
    ref
) {
    return (
        <button
            ref={ref}
            type={type}
            disabled={disabled || loading}
            className={cn(
                'inline-flex items-center whitespace-nowrap rounded font-medium transition-colors',
                'disabled:pointer-events-none disabled:opacity-40 disabled:saturate-[.3]',
                VARIANTS[variant],
                SIZES[size],
                className
            )}
            {...rest}
        >
            {loading ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden /> : icon}
            {children}
        </button>
    );
});
