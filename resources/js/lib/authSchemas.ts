import { z } from 'zod';

export const loginSchema = z.object({
    email: z.string().trim().email('Enter a valid email address.'),
    password: z.string().min(1, 'Password is required.'),
    remember: z.boolean().optional(),
});

export const registerSchema = z
    .object({
        organization_name: z.string().trim().min(2, 'Organization name must be at least 2 characters.'),
        name: z.string().trim().min(1, 'Name is required.'),
        email: z.string().trim().email('Enter a valid email address.'),
        password: z.string().min(12, 'Password must be at least 12 characters.').max(128),
        password_confirmation: z.string(),
    })
    .refine((d) => d.password === d.password_confirmation, {
        message: 'Passwords do not match.',
        path: ['password_confirmation'],
    });

export const forgotPasswordSchema = z.object({
    email: z.string().trim().email('Enter a valid email address.'),
});

export const resetPasswordSchema = z
    .object({
        token: z.string().min(1, 'Reset token is missing.'),
        password: z.string().min(12, 'Password must be at least 12 characters.').max(128),
        password_confirmation: z.string(),
    })
    .refine((d) => d.password === d.password_confirmation, {
        message: 'Passwords do not match.',
        path: ['password_confirmation'],
    });

export const passwordChangeSchema = z
    .object({
        current_password: z.string().min(1, 'Current password is required.'),
        password: z.string().min(12, 'Password must be at least 12 characters.').max(128),
        password_confirmation: z.string(),
    })
    .refine((d) => d.password === d.password_confirmation, {
        message: 'Passwords do not match.',
        path: ['password_confirmation'],
    });

export const createTokenSchema = z.object({
    name: z.string().trim().min(1, 'Token name is required.').max(100),
    scopes: z.array(z.string()).min(1, 'Select at least one scope.'),
    expires_at: z.string().optional(),
});
