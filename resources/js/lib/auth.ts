import type { AuthUserDTO } from '@/types';

export function can(user: AuthUserDTO | null | undefined, permission: string): boolean {
    if (!user) {
        return false;
    }
    return user.permissions.includes(permission);
}
