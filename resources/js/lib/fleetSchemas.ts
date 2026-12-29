import { z } from 'zod';

const uniqueIDRegex = /^[A-Za-z0-9._:-]{3,64}$/;

export const deviceSchema = z.object({
    name: z.string().trim().min(1, 'Device name is required.').max(120),
    unique_id: z.string().trim().regex(uniqueIDRegex, 'Unique ID must be 3-64 characters matching [A-Za-z0-9._:-].'),
    group_id: z.string().optional(),
    category: z.string().min(1),
    model: z.string().max(80).optional(),
});

export const geofenceSchema = z
    .object({
        name: z.string().trim().min(1, 'Geofence name is required.').max(120),
        description: z.string().max(500).optional(),
        area_type: z.enum(['circle', 'polygon', 'linestring']),
        geojson: z.string().trim().min(2, 'GeoJSON geometry is required.'),
        radius_m: z.string().optional(),
    })
    .superRefine((data, ctx) => {
        try {
            JSON.parse(data.geojson);
        } catch {
            ctx.addIssue({ code: 'custom', path: ['geojson'], message: 'GeoJSON must be valid JSON.' });
        }
        if (data.area_type === 'circle' || data.area_type === 'linestring') {
            const n = Number(data.radius_m);
            const max = data.area_type === 'circle' ? 1_000_000 : 50_000;
            if (!Number.isFinite(n) || n < 1 || n > max) {
                ctx.addIssue({
                    code: 'custom',
                    path: ['radius_m'],
                    message: `Radius must be between 1 and ${max} meters.`,
                });
            }
        }
    });

export const driverSchema = z.object({
    name: z.string().trim().min(1, 'Driver name is required.').max(120),
    unique_id: z.string().trim().regex(uniqueIDRegex, 'Driver ID must be 3-64 characters matching [A-Za-z0-9._:-].'),
    phone: z.string().max(40).optional(),
    license_number: z.string().max(64).optional(),
});

export const maintenanceSchema = z.object({
    name: z.string().trim().min(1, 'Plan name is required.').max(120),
    type: z.enum(['totalDistance', 'odometer', 'hours']),
    start_value: z.number().min(0, 'Start value must be >= 0.'),
    period_value: z.number().positive('Period value must be > 0.'),
});
