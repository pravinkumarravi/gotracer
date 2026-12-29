package notifiers

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"html"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// SMTPNotifier delivers plain-text + HTML alert emails over SMTP (Mailpit locally or STARTTLS/TLS in prod).
type SMTPNotifier struct {
	host        string
	port        int
	fromAddress string
	fromName    string
	username    string
	password    string
	useTLS      bool
	timeout     time.Duration
}

func NewSMTPNotifier(host string, port int, fromAddress, fromName string, timeout time.Duration) *SMTPNotifier {
	if port <= 0 {
		port = 1025
	}
	if strings.TrimSpace(fromAddress) == "" {
		fromAddress = "alerts@traccar-go.local"
	}
	if strings.TrimSpace(fromName) == "" {
		fromName = "Traccar Go"
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &SMTPNotifier{
		host:        strings.TrimSpace(host),
		port:        port,
		fromAddress: strings.TrimSpace(fromAddress),
		fromName:    strings.TrimSpace(fromName),
		timeout:     timeout,
	}
}

func (n *SMTPNotifier) Channel() string { return "email" }

func (n *SMTPNotifier) Send(ctx context.Context, payload AlertPayload) Result {
	if n.host == "" || len(payload.Recipients) == 0 {
		return Result{Err: fmt.Errorf("smtp host or recipients missing")}
	}
	addr := net.JoinHostPort(n.host, fmt.Sprintf("%d", n.port))
	subject := fmt.Sprintf("[Traccar Go] Alert: %s", sanitizeHeader(payload.Type))
	if payload.DeviceName != "" {
		subject = fmt.Sprintf("[Traccar Go] %s — %s", sanitizeHeader(payload.Type), sanitizeHeader(payload.DeviceName))
	}

	msg := buildMultipartEmail(n.fromName, n.fromAddress, payload.Recipients, subject, payload)

	dialer := &net.Dialer{Timeout: n.timeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return Result{Err: fmt.Errorf("smtp dial failed: %w", err)}
	}
	defer func() { _ = conn.Close() }()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(n.timeout))
	}

	client, err := smtp.NewClient(conn, n.host)
	if err != nil {
		return Result{Err: fmt.Errorf("smtp client init failed: %w", err)}
	}
	defer func() { _ = client.Close() }()

	if ok, _ := client.Extension("STARTTLS"); ok && n.useTLS {
		if err := client.StartTLS(&tls.Config{ServerName: n.host, MinVersion: tls.VersionTLS12}); err != nil {
			return Result{Err: fmt.Errorf("smtp starttls failed: %w", err)}
		}
	}
	if n.username != "" {
		auth := smtp.PlainAuth("", n.username, n.password, n.host)
		if err := client.Auth(auth); err != nil {
			return Result{Err: fmt.Errorf("smtp auth failed")}
		}
	}
	if err := client.Mail(n.fromAddress); err != nil {
		return Result{Err: fmt.Errorf("smtp MAIL FROM failed: %w", err)}
	}
	for _, rcpt := range payload.Recipients {
		rcpt = strings.TrimSpace(rcpt)
		if rcpt == "" {
			continue
		}
		if err := client.Rcpt(rcpt); err != nil {
			return Result{Err: fmt.Errorf("smtp RCPT TO failed: %w", err)}
		}
	}
	wc, err := client.Data()
	if err != nil {
		return Result{Err: fmt.Errorf("smtp DATA failed: %w", err)}
	}
	if _, err := wc.Write(msg); err != nil {
		_ = wc.Close()
		return Result{Err: fmt.Errorf("smtp body write failed: %w", err)}
	}
	if err := wc.Close(); err != nil {
		return Result{Err: fmt.Errorf("smtp DATA close failed: %w", err)}
	}
	_ = client.Quit()
	return Result{}
}

func buildMultipartEmail(fromName, fromAddr string, recipients []string, subject string, p AlertPayload) []byte {
	boundary := "traccar-go-alert-boundary"
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s <%s>\r\n", sanitizeHeader(fromName), sanitizeHeader(fromAddr))
	fmt.Fprintf(&buf, "To: %s\r\n", sanitizeHeader(strings.Join(recipients, ", ")))
	fmt.Fprintf(&buf, "Subject: %s\r\n", subject)
	fmt.Fprintf(&buf, "MIME-Version: 1.0\r\n")
	fmt.Fprintf(&buf, "Content-Type: multipart/alternative; boundary=%q\r\n\r\n", boundary)

	// Plain text part
	fmt.Fprintf(&buf, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n", boundary)
	fmt.Fprintf(&buf, "Alert: %s\r\nRule: %s\r\nDevice: %s (%s)\r\nTime (UTC): %s\r\n\r\n",
		p.Type, p.RuleName, p.DeviceName, p.DeviceID.String(), p.EventTime.UTC().Format(time.RFC3339))

	// HTML part
	fmt.Fprintf(&buf, "--%s\r\nContent-Type: text/html; charset=utf-8\r\n\r\n", boundary)
	fmt.Fprintf(&buf, "<h3>Alert: %s</h3><p><strong>Rule:</strong> %s<br><strong>Device:</strong> %s (<code>%s</code>)<br><strong>Time (UTC):</strong> %s</p>\r\n",
		html.EscapeString(p.Type), html.EscapeString(p.RuleName), html.EscapeString(p.DeviceName), html.EscapeString(p.DeviceID.String()), html.EscapeString(p.EventTime.UTC().Format(time.RFC3339)))
	fmt.Fprintf(&buf, "--%s--\r\n", boundary)
	return buf.Bytes()
}

func sanitizeHeader(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}
