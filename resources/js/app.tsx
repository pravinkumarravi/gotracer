import '../css/app.css';
import { createInertiaApp } from '@inertiajs/react';

import { ErrorBoundary } from '@/components/layout/ErrorBoundary';
import { Toaster } from '@/components/ui/sonner';

void createInertiaApp({
    serverHead: true,
    progress: {
        color: '#F53003',
    },
    withApp(app) {
        return (
            <ErrorBoundary>
                {app}
                <Toaster />
            </ErrorBoundary>
        );
    },
});
