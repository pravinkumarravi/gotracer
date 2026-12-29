export type SpeedUnit = 'kph' | 'mph' | 'kn';
export type DistanceUnit = 'km' | 'mi' | 'nmi';

export function formatSpeed(kph: number, unit: SpeedUnit = 'kph'): string {
    if (!Number.isFinite(kph)) {
        return `0.0 ${unit}`;
    }
    switch (unit) {
        case 'mph':
            return `${(kph * 0.6213711922).toFixed(1)} mph`;
        case 'kn':
            return `${(kph * 0.5399568035).toFixed(1)} kn`;
        default:
            return `${kph.toFixed(1)} kph`;
    }
}

export function formatDistance(meters: number, unit: DistanceUnit = 'km'): string {
    if (!Number.isFinite(meters)) {
        return `0.00 ${unit}`;
    }
    switch (unit) {
        case 'mi':
            return `${(meters / 1609.344).toFixed(2)} mi`;
        case 'nmi':
            return `${(meters / 1852.0).toFixed(2)} nmi`;
        default:
            return `${(meters / 1000.0).toFixed(2)} km`;
    }
}

export function formatCoord(value: number, axis: 'lat' | 'lon'): string {
    const dir = axis === 'lat' ? (value >= 0 ? 'N' : 'S') : value >= 0 ? 'E' : 'W';
    return `${Math.abs(value).toFixed(5)}° ${dir}`;
}

export function formatUTCDateTime(iso: string | null | undefined, timezone = 'UTC'): string {
    if (!iso) {
        return '—';
    }
    const d = new Date(iso);
    if (Number.isNaN(d.getTime())) {
        return '—';
    }
    try {
        return new Intl.DateTimeFormat('en-US', {
            dateStyle: 'medium',
            timeStyle: 'short',
            timeZone: timezone,
        }).format(d);
    } catch {
        return d.toISOString();
    }
}
