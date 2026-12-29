import * as React from 'react';

import { Button } from '@/components/ui/button';
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';

interface State {
    hasError: boolean;
}

export class ErrorBoundary extends React.Component<{ children: React.ReactNode }, State> {
    state: State = { hasError: false };

    static getDerivedStateFromError(): State {
        return { hasError: true };
    }

    componentDidCatch(error: Error, info: React.ErrorInfo): void {
        console.error('Unhandled UI error:', error, info);
    }

    render(): React.ReactNode {
        if (this.state.hasError) {
            return (
                <div className="flex min-h-screen items-center justify-center bg-background p-6">
                    <Card className="w-full max-w-md">
                        <CardHeader>
                            <CardTitle>Something went wrong</CardTitle>
                            <CardDescription>
                                An unexpected interface error occurred. Reload the page to continue.
                            </CardDescription>
                        </CardHeader>
                        <CardContent>
                            <Button onClick={() => window.location.reload()}>Reload page</Button>
                        </CardContent>
                    </Card>
                </div>
            );
        }

        return this.props.children;
    }
}
