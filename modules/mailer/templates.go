package mailer

import (
	"catatan-keuangan/modules/common"
	"fmt"
	"html"
	"strings"
)

func buildPasswordResetEmail(resetURL string) (subject, textBody, htmlBody string) {
	subject = "Reset Password Natakas"
	textBody = fmt.Sprintf(
		"Halo,\n\nKami menerima permintaan untuk mereset password akun Natakas Anda.\n\nKlik tautan berikut untuk membuat password baru (berlaku selama 30 menit):\n%s\n\nJika Anda tidak merasa meminta reset password, abaikan email ini.\n\nSalam,\nTim Natakas",
		resetURL,
	)
	escapedURL := html.EscapeString(resetURL)
	htmlBody = fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#18181b;">
  <div style="max-width:520px;margin:0 auto;background:#ffffff;border-radius:12px;padding:32px;border:1px solid #e4e4e7;">
    <h2 style="margin:0 0 12px;font-size:20px;color:#18181b;">Reset Password Natakas</h2>
    <p style="margin:0 0 16px;font-size:14px;line-height:1.6;color:#3f3f46;">
      Kami menerima permintaan untuk mereset password akun Natakas Anda. Klik tombol di bawah ini untuk membuat password baru. Tautan ini berlaku selama <strong>30 menit</strong>.
    </p>
    <p style="margin:24px 0;text-align:center;">
      <a href="%s" style="display:inline-block;padding:12px 24px;background-color:#2563eb;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">Reset Password</a>
    </p>
    <p style="margin:0 0 8px;font-size:12px;color:#71717a;">Jika tombol di atas tidak berfungsi, salin dan buka tautan berikut di browser Anda:</p>
    <p style="margin:0 0 20px;font-size:12px;word-break:break-all;color:#2563eb;">%s</p>
    <hr style="border:none;border-top:1px solid #e4e4e7;margin:20px 0;">
    <p style="margin:0;font-size:12px;color:#71717a;">Jika Anda tidak meminta reset password, abaikan email ini. Password akun Anda tetap aman.</p>
  </div>
</body>
</html>`, escapedURL, escapedURL)
	return subject, textBody, htmlBody
}

func buildEmailVerificationEmail(userName, verifyURL string) (subject, textBody, htmlBody string) {
	displayName := strings.TrimSpace(userName)
	if displayName == "" {
		displayName = "Pengguna"
	}

	subject = "Verifikasi Email Natakas"
	textBody = fmt.Sprintf(
		"Halo %s,\n\nTerima kasih telah mendaftar di Natakas!\n\nKlik tautan berikut untuk memverifikasi alamat email Anda (berlaku selama 24 jam):\n%s\n\nJika Anda tidak merasa mendaftar di Natakas, abaikan email ini.\n\nSalam,\nTim Natakas",
		displayName,
		verifyURL,
	)
	escapedName := html.EscapeString(displayName)
	escapedURL := html.EscapeString(verifyURL)
	htmlBody = fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#18181b;">
  <div style="max-width:520px;margin:0 auto;background:#ffffff;border-radius:12px;padding:32px;border:1px solid #e4e4e7;">
    <h2 style="margin:0 0 12px;font-size:20px;color:#18181b;">Verifikasi Email Natakas</h2>
    <p style="margin:0 0 16px;font-size:14px;line-height:1.6;color:#3f3f46;">
      Halo <strong>%s</strong>, terima kasih telah mendaftar di Natakas. Klik tombol di bawah ini untuk memverifikasi alamat email Anda dan mengaktifkan akun. Tautan ini berlaku selama <strong>24 jam</strong>.
    </p>
    <p style="margin:24px 0;text-align:center;">
      <a href="%s" style="display:inline-block;padding:12px 24px;background-color:#16a34a;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">Verifikasi Email</a>
    </p>
    <p style="margin:0 0 8px;font-size:12px;color:#71717a;">Jika tombol di atas tidak berfungsi, salin dan buka tautan berikut di browser Anda:</p>
    <p style="margin:0 0 20px;font-size:12px;word-break:break-all;color:#16a34a;">%s</p>
    <hr style="border:none;border-top:1px solid #e4e4e7;margin:20px 0;">
    <p style="margin:0;font-size:12px;color:#71717a;">Jika Anda tidak merasa mendaftar di Natakas, silakan abaikan email ini.</p>
  </div>
</body>
</html>`, escapedName, escapedURL, escapedURL)
	return subject, textBody, htmlBody
}

func buildEmailChangeVerificationEmail(userName, verifyURL string) (subject, textBody, htmlBody string) {
	displayName := strings.TrimSpace(userName)
	if displayName == "" {
		displayName = "Pengguna"
	}

	subject = "Konfirmasi Perubahan Email Natakas"
	textBody = fmt.Sprintf(
		"Halo %s,\n\nKami menerima permintaan untuk mengubah alamat email akun Natakas Anda ke alamat ini.\n\nKlik tautan berikut untuk mengonfirmasi perubahan email (berlaku selama 30 menit):\n%s\n\nJika Anda tidak meminta perubahan ini, abaikan email ini. Email akun Anda tidak akan berubah.\n\nSalam,\nTim Natakas",
		displayName,
		verifyURL,
	)
	escapedName := html.EscapeString(displayName)
	escapedURL := html.EscapeString(verifyURL)
	htmlBody = fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#18181b;">
  <div style="max-width:520px;margin:0 auto;background:#ffffff;border-radius:12px;padding:32px;border:1px solid #e4e4e7;">
    <h2 style="margin:0 0 12px;font-size:20px;color:#18181b;">Konfirmasi Perubahan Email Natakas</h2>
    <p style="margin:0 0 16px;font-size:14px;line-height:1.6;color:#3f3f46;">
      Halo <strong>%s</strong>, kami menerima permintaan untuk mengubah alamat email akun Natakas Anda ke alamat email ini. Tautan ini berlaku selama <strong>30 menit</strong>.
    </p>
    <p style="margin:24px 0;text-align:center;">
      <a href="%s" style="display:inline-block;padding:12px 24px;background-color:#16a34a;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">Konfirmasi Email Baru</a>
    </p>
    <p style="margin:0 0 8px;font-size:12px;color:#71717a;">Jika tombol di atas tidak berfungsi, salin dan buka tautan berikut di browser Anda:</p>
    <p style="margin:0 0 20px;font-size:12px;word-break:break-all;color:#16a34a;">%s</p>
    <hr style="border:none;border-top:1px solid #e4e4e7;margin:20px 0;">
    <p style="margin:0;font-size:12px;color:#71717a;">Jika Anda tidak meminta perubahan ini, abaikan email ini. Alamat email akun Anda tidak akan berubah.</p>
  </div>
</body>
</html>`, escapedName, escapedURL, escapedURL)
	return subject, textBody, htmlBody
}

func formatRoleLabel(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin":
		return "Admin"
	case "owner":
		return "Owner"
	default:
		return "Member"
	}
}

func buildGroupInvitationEmail(params GroupInvitationEmailParams) (subject, textBody, htmlBody string) {
	groupName := strings.TrimSpace(params.GroupName)
	if groupName == "" {
		groupName = "Grup Natakas"
	}
	inviterName := strings.TrimSpace(params.InviterName)
	if inviterName == "" {
		inviterName = "Seseorang"
	}
	roleLabel := formatRoleLabel(params.Role)
	expiresHours := params.ExpiresInHours
	if expiresHours <= 0 {
		expiresHours = 48
	}

	expiryNote := fmt.Sprintf("%d jam", expiresHours)
	if !params.ExpiresAt.IsZero() {
		expiryNote = fmt.Sprintf(
			"%d jam (hingga %s WIB)",
			expiresHours,
			params.ExpiresAt.In(common.JakartaLocation()).Format("02 Jan 2006, 15:04"),
		)
	}

	subject = fmt.Sprintf("Undangan bergabung ke grup %q di Natakas", groupName)
	textBody = fmt.Sprintf(
		"Halo,\n\n%s mengundang Anda untuk bergabung ke grup \"%s\" di Natakas sebagai %s.\n\nKlik tautan berikut untuk menerima undangan:\n%s\n\nAtau masukkan kode undangan berikut di menu Grup -> Gabung via Kode:\n%s\n\nUndangan ini berlaku selama %s.\n\nBelum punya akun Natakas? Daftar terlebih dahulu menggunakan alamat email ini, lalu buka kembali tautan di atas atau cek menu Grup / Notifikasi setelah masuk.\n\nJika Anda tidak mengharapkan undangan ini, silakan abaikan email ini.\n\nSalam,\nTim Natakas",
		inviterName,
		groupName,
		roleLabel,
		params.InviteURL,
		params.Token,
		expiryNote,
	)

	escapedGroup := html.EscapeString(groupName)
	escapedInviter := html.EscapeString(inviterName)
	escapedRole := html.EscapeString(roleLabel)
	escapedURL := html.EscapeString(params.InviteURL)
	escapedToken := html.EscapeString(params.Token)
	escapedExpiry := html.EscapeString(expiryNote)

	htmlBody = fmt.Sprintf(`<!DOCTYPE html>
<html lang="id">
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1.0"></head>
<body style="margin:0;padding:24px;background-color:#f4f4f5;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#18181b;">
  <div style="max-width:540px;margin:0 auto;background:#ffffff;border-radius:12px;padding:32px;border:1px solid #e4e4e7;">
    <h2 style="margin:0 0 12px;font-size:20px;color:#18181b;">Undangan Bergabung ke Grup</h2>
    <p style="margin:0 0 16px;font-size:14px;line-height:1.6;color:#3f3f46;">
      <strong>%s</strong> mengundang Anda untuk bergabung ke grup <strong>%s</strong> di Natakas sebagai <strong>%s</strong>.
    </p>
    <p style="margin:24px 0;text-align:center;">
      <a href="%s" style="display:inline-block;padding:12px 24px;background-color:#16a34a;color:#ffffff;text-decoration:none;border-radius:8px;font-weight:600;font-size:14px;">Terima Undangan</a>
    </p>
    <div style="margin:20px 0;padding:14px 16px;background-color:#f4f4f5;border-radius:8px;border:1px solid #e4e4e7;">
      <p style="margin:0 0 6px;font-size:12px;color:#52525b;">Kode Token Undangan Manual (menu Grup &rarr; Gabung via Kode):</p>
      <p style="margin:0;font-family:ui-monospace,SFMono-Regular,Menlo,Monaco,Consolas,monospace;font-size:13px;word-break:break-all;color:#18181b;font-weight:600;">%s</p>
    </div>
    <p style="margin:0 0 8px;font-size:12px;color:#71717a;">Jika tombol di atas tidak berfungsi, salin dan buka tautan berikut di browser Anda:</p>
    <p style="margin:0 0 16px;font-size:12px;word-break:break-all;color:#16a34a;">%s</p>
    <p style="margin:0 0 16px;font-size:12px;color:#52525b;">
      Undangan ini berlaku selama <strong>%s</strong>.
    </p>
    <p style="margin:0 0 16px;font-size:12px;line-height:1.5;color:#52525b;">
      Belum punya akun Natakas? Daftar terlebih dahulu menggunakan alamat email ini, lalu buka tautan di atas atau cek menu <strong>Grup</strong> / <strong>Notifikasi</strong> setelah masuk.
    </p>
    <hr style="border:none;border-top:1px solid #e4e4e7;margin:20px 0;">
    <p style="margin:0;font-size:12px;color:#71717a;">Jika Anda tidak mengharapkan undangan ini, silakan abaikan email ini.</p>
  </div>
</body>
</html>`, escapedInviter, escapedGroup, escapedRole, escapedURL, escapedToken, escapedURL, escapedExpiry)

	return subject, textBody, htmlBody
}
