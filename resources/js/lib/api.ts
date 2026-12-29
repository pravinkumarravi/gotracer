interface ApiErrorPayload {
    error?: {
        code?: string;
        message?: string;
        details?: Record<string, string[]>;
        request_id?: string;
    };
}

export class ApiError extends Error {
    code: string;
    status: number;
    details?: Record<string, string[]>;

    constructor(status: number, code: string, message: string, details?: Record<string, string[]>) {
        super(message);
        this.status = status;
        this.code = code;
        this.details = details;
    }
}

function readCookie(name: string): string | null {
    const match = document.cookie.match(new RegExp(`(?:^|; )${name}=([^;]*)`));
    return match ? decodeURIComponent(match[1]) : null;
}

export async function apiRequest<T>(url: string, init: RequestInit = {}): Promise<T> {
    const headers = new Headers(init.headers);
    headers.set('Accept', 'application/json');
    if (init.body && !headers.has('Content-Type')) {
        headers.set('Content-Type', 'application/json');
    }
    const xsrf = readCookie('XSRF-TOKEN');
    if (xsrf && !headers.has('X-XSRF-TOKEN')) {
        headers.set('X-XSRF-TOKEN', xsrf);
    }

    const res = await fetch(url, {
        ...init,
        credentials: 'same-origin',
        headers,
    });

    if (res.status === 204) {
        return undefined as T;
    }

    const text = await res.text();
    let parsed: unknown = null;
    if (text) {
        try {
            parsed = JSON.parse(text);
        } catch {
            parsed = null;
        }
    }

    if (!res.ok) {
        const errBody = (parsed as ApiErrorPayload | null)?.error;
        throw new ApiError(
            res.status,
            errBody?.code || 'request_failed',
            errBody?.message || `Request failed (${res.status})`,
            errBody?.details,
        );
    }

    return parsed as T;
}
