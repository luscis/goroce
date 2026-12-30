package controller

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

func mailMessage(c *mailConfig, to string, e mailEvent) string {
	zh, en := "邮件发送测试", "Test notification"
	for _, t := range mailTopics {
		if t.ID == e.Topic {
			zh, en = t.ZH, t.EN
			break
		}
	}
	subject := "[GoRoCE] " + zh + " / " + en
	if e.CongestionLevel > 0 {
		subject += fmt.Sprintf(" · L%d", e.CongestionLevel)
	}
	if e.Device != "" {
		subject += " · " + e.Device + " " + e.Port
	}
	subject = strings.Join(strings.Fields(subject), " ")
	var out strings.Builder
	fmt.Fprintf(&out, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\n", c.From, to, time.Now().Format(time.RFC1123Z), mime.QEncoding.Encode("UTF-8", subject))
	out.WriteString("Auto-Submitted: auto-generated\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n")
	body := quotedprintable.NewWriter(&out)
	fmt.Fprintf(body, "%s / %s\n\n时间 / Time: %s\n", zh, en, e.At.Format(time.RFC3339))
	if e.Environment != "" {
		fmt.Fprintf(body, "环境 / Environment: %s\n", e.Environment)
	}
	if e.Device != "" {
		fmt.Fprintf(body, "设备 / Device: %s\n", e.Device)
	}
	if e.Port != "" {
		fmt.Fprintf(body, "端口 / Port: %s\n", e.Port)
	}
	if e.Topic == "pfc" {
		direction := map[string]string{
			"RX": "接收 / Receive (RX)", "TX": "发送 / Send (TX)",
			"RX/TX": "双向 / Both (RX/TX)", "unknown": "方向未知 / Unknown",
		}[e.PFC.direction()]
		fmt.Fprintf(body, "本端方向 / Local direction: %s\n", direction)
		if b := e.PFC; b != nil {
			writeDelta := func(label string, value *uint64, unit string) {
				if positivePFC(value) {
					fmt.Fprintf(body, "%s +%d %s\n", label, *value, unit)
				}
			}
			writeDelta("P3 RX", b.RXFrames, "帧 / frames")
			writeDelta("P3 TX", b.TXFrames, "帧 / frames")
			writeDelta("合计 / Total", b.Frames, "帧 / frames")
			writeDelta("P3 TX 暂停时长 / Pause duration", b.TXDurationUS, "µs")
			writeDelta("P3 TX 暂停时长 / Pause duration", b.TXDurationRaw, "原始值 / raw")
		}
	}
	if c.PublicURL != "" {
		fmt.Fprintf(body, "\nGoRoCE: %s\n", c.PublicURL)
	}
	body.Close()
	return out.String()
}

// Return only the failing stage. SMTP replies may contain credentials or
// recipient details and must not be reflected in API errors or logs.
func sendSMTP(ctx context.Context, c *mailConfig, to string, e mailEvent) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	raw, err := new(net.Dialer).DialContext(ctx, "tcp", addr)
	if err != nil {
		return errors.New("smtp_connect")
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	raw.SetDeadline(deadline)
	cfg := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	conn := raw
	if c.Security == "tls" {
		secured := tls.Client(raw, cfg)
		if secured.HandshakeContext(ctx) != nil {
			return errors.New("smtp_tls")
		}
		conn = secured
	}
	client, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return errors.New("smtp_greeting")
	}
	defer client.Close()
	if c.Security == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); !ok || client.StartTLS(cfg) != nil {
			return errors.New("smtp_tls")
		}
	}
	if c.Username != "" {
		if _, ok := client.TLSConnectionState(); !ok || client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)) != nil {
			return errors.New("smtp_auth")
		}
	}
	if client.Mail(c.From) != nil {
		return errors.New("smtp_sender")
	}
	if client.Rcpt(to) != nil {
		return errors.New("smtp_recipient")
	}
	data, err := client.Data()
	if err != nil {
		return errors.New("smtp_data")
	}
	if _, err := data.Write([]byte(mailMessage(c, to, e))); err != nil || data.Close() != nil {
		return errors.New("smtp_data")
	}
	// DATA was accepted. A failed QUIT must not trigger a duplicate.
	client.Quit()
	return nil
}
