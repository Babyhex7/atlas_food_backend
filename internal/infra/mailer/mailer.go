package mailer

import (
	"crypto/tls"
	"fmt"
	"log"
	"mime"
	"net"
	"net/smtp"
	"strings"
	"time"
)

// Batas waktu koneksi & sesi SMTP. smtp.SendMail bawaan tidak punya timeout,
// sehingga server SMTP yang macet bisa menggantung goroutine pengirim selamanya.
const (
	dialTimeout    = 10 * time.Second
	sessionTimeout = 30 * time.Second
)

// Mailer - pengirim email sederhana berbasis net/smtp (tanpa dependensi tambahan).
type Mailer interface {
	Send(to, subject, textBody string) error
	Enabled() bool
}

// Config - kredensial SMTP. Host kosong = email tidak dikirim.
type Config struct {
	Host     string
	Port     string
	User     string
	Password string
	From     string
	// DevLogBody: bila SMTP belum diatur, isi email (termasuk link reset) dicetak
	// ke log. HANYA untuk pengembangan: di produksi log bisa dibaca banyak pihak,
	// dan link reset di log sama dengan akses ke akun pengguna.
	DevLogBody bool
}

type smtpMailer struct {
	cfg Config
}

// New membuat mailer. Sengaja tidak gagal saat SMTP belum diatur: fitur yang
// bergantung pada email (reset password) tetap bisa diuji di lingkungan dev.
func New(cfg Config) Mailer {
	return &smtpMailer{cfg: cfg}
}

func (m *smtpMailer) Enabled() bool {
	return strings.TrimSpace(m.cfg.Host) != "" && strings.TrimSpace(m.cfg.From) != ""
}

func (m *smtpMailer) Send(to, subject, textBody string) error {
	if !m.Enabled() {
		if m.cfg.DevLogBody {
			log.Printf("[mailer] SMTP belum dikonfigurasi (mode dev), email ke %s tidak dikirim. Isi:\n%s", maskEmail(to), textBody)
		} else {
			log.Printf("[mailer] SMTP belum dikonfigurasi, email ke %s tidak dikirim. Isi SMTP_HOST/SMTP_FROM.", maskEmail(to))
		}
		return nil
	}
	// Tolak CR/LF di header untuk mencegah header injection lewat alamat/subjek.
	if strings.ContainsAny(to, "\r\n") || strings.ContainsAny(subject, "\r\n") {
		return fmt.Errorf("header email tidak valid")
	}
	headers := []string{
		"From: " + m.cfg.From,
		"To: " + to,
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: 8bit",
	}
	msg := strings.Join(headers, "\r\n") + "\r\n\r\n" + strings.ReplaceAll(textBody, "\n", "\r\n")
	return m.deliver(to, []byte(msg))
}

// deliver mengirim satu pesan dengan timeout. Port 465 memakai TLS langsung
// (implicit TLS); port lain (587/25) memakai STARTTLS bila server mendukung.
func (m *smtpMailer) deliver(to string, msg []byte) error {
	addr := net.JoinHostPort(m.cfg.Host, m.cfg.Port)
	dialer := &net.Dialer{Timeout: dialTimeout}
	tlsCfg := &tls.Config{ServerName: m.cfg.Host, MinVersion: tls.VersionTLS12}

	var conn net.Conn
	var err error
	if m.cfg.Port == "465" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsCfg)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("koneksi SMTP: %w", err)
	}
	if err := conn.SetDeadline(time.Now().Add(sessionTimeout)); err != nil {
		conn.Close()
		return err
	}

	c, err := smtp.NewClient(conn, m.cfg.Host)
	if err != nil {
		conn.Close()
		return fmt.Errorf("sesi SMTP: %w", err)
	}
	defer c.Close()

	if m.cfg.Port != "465" {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return fmt.Errorf("STARTTLS: %w", err)
			}
		}
	}
	if m.cfg.User != "" {
		// PlainAuth menolak mengirim kredensial lewat koneksi tanpa TLS (kecuali localhost).
		if err := c.Auth(smtp.PlainAuth("", m.cfg.User, m.cfg.Password, m.cfg.Host)); err != nil {
			return fmt.Errorf("auth SMTP: %w", err)
		}
	}
	if err := c.Mail(m.cfg.From); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

// maskEmail menyamarkan alamat di log agar data pribadi responden tidak bocor utuh.
func maskEmail(email string) string {
	at := strings.Index(email, "@")
	if at <= 1 {
		return "***"
	}
	return email[:1] + "***" + email[at:]
}
