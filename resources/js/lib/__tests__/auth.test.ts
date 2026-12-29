import { describe, expect, it } from 'vitest';

import { can } from '@/lib/auth';
import { createTokenSchema, loginSchema, resetPasswordSchema } from '@/lib/authSchemas';
import type { AuthUserDTO } from '@/types';

const sampleUser: AuthUserDTO = {
    id: 'u1',
    organization_id: 'o1',
    organization_name: 'Demo Fleet',
    name: 'Fleet Owner',
    email: 'admin@traccar-go.local',
    role: 'owner',
    timezone: 'UTC',
    distance_unit: 'km',
    speed_unit: 'kph',
    permissions: ['users:read', 'groups:read'],
};

describe('can()', () => {
    it('returns false for null or undefined user', () => {
        expect(can(null, 'users:read')).toBe(false);
        expect(can(undefined, 'users:read')).toBe(false);
    });

    it('matches permissions accurately', () => {
        expect(can(sampleUser, 'users:read')).toBe(true);
        expect(can(sampleUser, 'org:transfer_owner')).toBe(false);
    });
});

describe('authSchemas', () => {
    it('rejects malformed email in loginSchema', () => {
        expect(loginSchema.safeParse({ email: 'not-an-email', password: 'x' }).success).toBe(false);
        expect(loginSchema.safeParse({ email: 'a@b.co', password: 'secret' }).success).toBe(true);
    });

    it('enforces min length and matching confirmation in resetPasswordSchema', () => {
        expect(
            resetPasswordSchema.safeParse({
                token: 'tok',
                password: 'short',
                password_confirmation: 'short',
            }).success,
        ).toBe(false);
        expect(
            resetPasswordSchema.safeParse({
                token: 'tok',
                password: 'LongEnoughPassword1!',
                password_confirmation: 'DifferentPassword1!',
            }).success,
        ).toBe(false);
        expect(
            resetPasswordSchema.safeParse({
                token: 'tok',
                password: 'LongEnoughPassword1!',
                password_confirmation: 'LongEnoughPassword1!',
            }).success,
        ).toBe(true);
    });

    it('requires at least one scope in createTokenSchema', () => {
        expect(createTokenSchema.safeParse({ name: 'CI', scopes: [] }).success).toBe(false);
        expect(createTokenSchema.safeParse({ name: 'CI', scopes: ['devices:read'] }).success).toBe(true);
    });
});
