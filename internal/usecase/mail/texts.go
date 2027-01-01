package mail

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"sa-ecommerce/server/internal/entity"
	"sa-ecommerce/server/internal/pkg/money"
	"sa-ecommerce/server/internal/pkg/token"
)

// lang picks between the two languages of every text.
type lang string

func (l lang) t(id, en string) string {
	if l == "en" {
		return en
	}
	return id
}

// Token is what a customer's link carries.
func Token(secret []byte, l *entity.CustomerLink) string {
	return token.Sign(secret, string(l.Purpose), l.ID)
}

// plainName is a name with nothing in it that a mail app turns into a link.
// Anyone can sign up or order with someone else's address, so a name must not
// carry an advertisement to them.
var plainName = regexp.MustCompile(`^[\p{L}\p{M}'’\- ]{1,60}$`)

func (l lang) hello(name string) string {
	if name = strings.TrimSpace(name); plainName.MatchString(name) {
		return l.t("Halo ", "Hello ") + name + ","
	}
	return l.t("Halo,", "Hello,")
}

var months = [2][12]string{
	{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"},
	{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
}

var jakarta = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Jakarta"); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*3600)
}()

func (l lang) time(at time.Time) string {
	at = at.In(jakarta)
	if l == "en" {
		return fmt.Sprintf("%d %s %d, %s WIB", at.Day(), months[1][at.Month()-1], at.Year(), at.Format("15:04"))
	}
	return fmt.Sprintf("%d %s %d, %s WIB", at.Day(), months[0][at.Month()-1], at.Year(), at.Format("15.04"))
}

func rupiah(d decimal.Decimal) string {
	s := money.String(d.Abs())
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	if d.IsNegative() {
		return "-Rp " + s
	}
	return "Rp " + s
}

func testView(l lang) *view {
	return &view{Lang: l,
		Subject:    l.t("Email uji berhasil", "Your test email works"),
		Heading:    l.t("Email toko Anda sudah berfungsi", "Your store's email works"),
		Paragraphs: []string{l.t("Ini email uji dari halaman Pengaturan. Pelanggan akan menerima email dengan tampilan seperti ini.", "This is a test from the Settings page. Your customers get emails that look like this one.")}}
}

func linkView(l lang, link *entity.CustomerLink, c *entity.Customer, url string) *view {
	v := &view{Lang: l}
	until := l.time(link.ExpiresAt)
	if link.Purpose == entity.LinkResetPassword && !c.HasPassword() {
		v.Subject = l.t("Lanjutkan akun Anda", "Finish your account")
		v.Heading = v.Subject
		v.Paragraphs = []string{l.hello(c.Name),
			l.t("Anda sudah terdaftar sebagai pelanggan di toko kami. Buat password untuk mulai belanja online dengan akun yang sama, lengkap dengan poinnya.",
				"You are already a customer of our stores. Set a password to shop online with the same account and its points.")}
		v.Button = &button{l.t("Buat Password", "Set a Password"), url}
		v.Note = l.t("Tautan ini berlaku sampai "+until+" dan hanya bisa dipakai sekali. Bila Anda tidak memintanya, abaikan email ini.",
			"This link works until "+until+" and only once. If you did not ask for it, ignore this email.")
		return v
	}
	if link.Purpose == entity.LinkResetPassword {
		v.Subject = l.t("Buat password baru", "Set a new password")
		v.Heading = v.Subject
		v.Paragraphs = []string{l.hello(c.Name),
			l.t("Kami menerima permintaan untuk mengganti password akun Anda. Klik tombol di bawah untuk membuat password baru.",
				"We received a request to change your account's password. Use the button below to set a new one.")}
		v.Button = &button{l.t("Buat Password Baru", "Set a New Password"), url}
		v.Note = l.t("Tautan ini berlaku sampai "+until+" dan hanya bisa dipakai sekali. Bila Anda tidak memintanya, abaikan email ini. Password Anda tidak berubah.",
			"This link works until "+until+" and only once. If you did not ask for it, ignore this email. Your password has not changed.")
		return v
	}
	v.Subject = l.t("Verifikasi email Anda", "Verify your email")
	v.Heading = v.Subject
	v.Paragraphs = []string{l.hello(c.Name),
		l.t("Pastikan alamat email ini milik Anda, supaya info pesanan dan tautan ganti password sampai ke orang yang tepat.",
			"Please confirm that this address is yours, so order updates and password links reach the right person.")}
	v.Button = &button{l.t("Verifikasi Email", "Verify Email"), url}
	v.Note = l.t("Tautan ini berlaku sampai "+until+". Bila Anda tidak membuat akun, abaikan email ini.",
		"This link works until "+until+". If you did not create an account, ignore this email.")
	return v
}

// orderView is nil for a kind that is not about an order.
func orderView(l lang, e *entity.Email, o *entity.Order, numbers, method, url string) *view {
	no := o.OrderNo
	v := &view{Lang: l, Button: &button{l.t("Lihat Pesanan", "View Order"), url}}
	v.Paragraphs = []string{l.hello(o.ContactName)}
	say := func(id, en string) { v.Paragraphs = append(v.Paragraphs, l.t(id, en)) }
	row := func(id, en, value string) {
		if value != "" {
			v.Rows = append(v.Rows, row{l.t(id, en), value})
		}
	}
	title := func(id, en string) {
		v.Heading = l.t(id, en)
		v.Subject = v.Heading + " · " + no
	}
	row("Nomor pesanan", "Order number", numbers)

	switch e.Kind {
	case entity.EmailOrderPlaced:
		if o.COD {
			title("Pesanan diterima, bayar di tempat", "Order received, pay on delivery")
			say("Terima kasih sudah berbelanja. Pesanan segera disiapkan dan diantar kurir toko. Siapkan pembayaran saat pesanan sampai, tunai atau QRIS.",
				"Thank you for your order. We are preparing it and our driver will bring it to you. Please have your payment ready when it arrives, in cash or with QRIS.")
			row("Bayar saat sampai", "Pay on arrival", rupiah(o.Total))
			row("Pengiriman", "Delivery", courier(o))
			v.goods(l, o)
			break
		}
		title("Pesanan menunggu pembayaran", "Your order is waiting for payment")
		say("Terima kasih sudah berbelanja. Selesaikan pembayaran sebelum batas waktunya agar pesanan tidak dibatalkan otomatis.",
			"Thank you for your order. Please pay before the deadline, or it is cancelled automatically.")
		row("Bayar sebelum", "Pay before", l.time(o.ExpiresAt))
		row("Metode pembayaran", "Payment method", method)
		if p := o.Payment; p != nil && p.CodeKind == "va" && p.Status == entity.PaymentPending {
			row("Nomor virtual account", "Virtual account number", grouped(p.Code))
		}
		v.transfer(l, o)
		v.Button.Label = l.t("Bayar Sekarang", "Pay Now")
		v.goods(l, o)
	case entity.EmailOrderPaid:
		title("Pembayaran diterima", "Payment received")
		if o.COD {
			say("Pembayaran di tempat untuk pesanan ini sudah kami terima. Terima kasih.",
				"We have received your payment on delivery for this order. Thank you.")
		} else if o.IsPickup() {
			say("Pembayaran Anda sudah kami terima dan pesanan segera disiapkan. Pesanan ini diambil di toko.",
				"We have received your payment and will prepare your order. You collect this order at the store.")
		} else {
			say("Pembayaran Anda sudah kami terima dan pesanan segera disiapkan. Nomor resi kami kirim lewat email setelah pesanan diserahkan ke kurir.",
				"We have received your payment and will prepare your order. We email the tracking number once the courier has it.")
		}
		if o.Invoice != nil {
			row("Nomor invoice", "Invoice number", o.Invoice.Number)
		}
		if o.PaidAt != nil {
			row("Dibayar", "Paid", l.time(*o.PaidAt))
		}
		row("Metode pembayaran", "Payment method", method)
		row("Pengiriman", "Delivery", courier(o))
		v.goods(l, o)
	case entity.EmailOrderShipped:
		title("Pesanan dalam pengiriman", "Your order is on its way")
		say("Pesanan Anda sudah diserahkan ke kurir. Setelah barang sampai dan sesuai, tekan \"Sudah saya terima\" di halaman pesanan.",
			"Your order is with the courier. Once it has arrived and all is well, confirm that you received it on the order page.")
		row("Kurir", "Courier", courier(o))
		if o.Shipment != nil {
			row("Nomor resi", "Tracking number", o.Shipment.TrackingNo)
		}
		if a := o.Address; a != nil {
			row("Tujuan", "Destination", strings.Join([]string{a.District, a.City, a.Province}, ", "))
		}
		v.items(o)
	case entity.EmailOrderCancelled:
		if o.Status == entity.OrderExpired {
			title("Pesanan dibatalkan karena belum dibayar", "Order cancelled: not paid in time")
			say("Kami belum menerima pembayaran sampai batas waktunya, jadi pesanan ini dibatalkan otomatis. Anda bisa memesan lagi kapan saja.",
				"We did not receive a payment before the deadline, so this order was cancelled. You are welcome to order again.")
		} else {
			title("Pesanan dibatalkan", "Your order was cancelled")
			say("Pesanan ini sudah dibatalkan.", "This order has been cancelled.")
			row("Alasan", "Reason", o.CancelReason)
		}
		if o.NeedsRefund {
			v.refund(l, o)
		}
		v.items(o)
	case entity.EmailCancelRefused:
		title("Permintaan batal tidak disetujui", "Your cancellation was not approved")
		say("Toko tidak bisa membatalkan pesanan ini, jadi pesanan tetap diproses.",
			"The store cannot cancel this order any more, so it goes on as planned.")
		row("Jawaban toko", "The store's answer", e.Detail)
	case entity.EmailTransferRejected:
		title("Transfer belum kami temukan", "We could not find your transfer")
		say("Kami sudah mengecek rekening toko, tetapi transfer untuk pesanan ini belum ditemukan. Periksa lagi, lalu kirim ulang bukti transfer di halaman pesanan.",
			"We checked our bank account but did not find the transfer for this order. Please check it and send the proof again on the order page.")
		row("Keterangan toko", "The store's note", e.Detail)
		row("Kirim ulang sebelum", "Send it again before", l.time(o.ExpiresAt))
		v.transfer(l, o)
	case entity.EmailRefundDue:
		title("Pembayaran Anda akan dikembalikan", "Your payment will be refunded")
		if o.RefundAccount != nil && o.RefundAccount.RejectReason != "" {
			title("Kami butuh rekening lain untuk refund", "We need another account for your refund")
			row("Kendala", "Problem", o.RefundAccount.RejectReason)
		} else {
			say("Kami menerima pembayaran yang tidak bisa dipakai untuk pesanan ini, misalnya karena masuk setelah batas waktu atau terbayar dua kali.",
				"We received a payment that this order could not use, for example because it came too late or twice.")
		}
		v.refund(l, o)
	case entity.EmailRefundSent:
		title("Dana sudah dikembalikan", "Your refund has been sent")
		say("Dana refund sudah kami kirim. Waktu masuknya mengikuti bank atau penyedia pembayaran Anda.",
			"We have sent your refund. When it arrives depends on your bank or payment provider.")
		if d, err := decimal.NewFromString(e.Detail); err == nil {
			row("Jumlah", "Amount", rupiah(d))
		}
		if a := o.RefundAccount; a != nil {
			row("Rekening tujuan", "Sent to", a.BankName+" "+entity.MaskAccount(a.AccountNumber))
		}
	default:
		return nil
	}
	return v
}

// transfer says where to send a payment by bank transfer, and exactly how much.
func (v *view) transfer(l lang, o *entity.Order) {
	p := o.Payment
	if p == nil || p.Transfer == nil || p.Status != entity.PaymentPending {
		return
	}
	t := p.Transfer
	v.Rows = append(v.Rows, row{l.t("Rekening tujuan", "Send to"), t.BankName + " " + t.AccountNumber},
		row{l.t("Atas nama", "Account holder"), t.AccountHolder},
		row{l.t("Jumlah transfer (harus tepat)", "Amount to send (exactly)"), rupiah(p.Amount)})
}

// refund says where the money goes, or asks for it.
func (v *view) refund(l lang, o *entity.Order) {
	if o.RefundState() == entity.RefundReady {
		a := o.RefundAccount
		v.Paragraphs = append(v.Paragraphs, l.t("Dana Anda akan kami kirim ke rekening di bawah ini. Kami beri tahu lewat email setelah dikirim.",
			"We will send your money to the account below, and email you once it is on its way."))
		v.Rows = append(v.Rows, row{l.t("Rekening tujuan", "Refund account"), a.BankName + " " + entity.MaskAccount(a.AccountNumber)})
		return
	}
	v.Paragraphs = append(v.Paragraphs, l.t("Isi rekening tujuan di halaman pesanan supaya dana Anda bisa kami kirim.",
		"Please enter a bank account on the order page, so we can send your money."))
	v.Button.Label = l.t("Isi Rekening Refund", "Enter Refund Account")
}

func (v *view) items(o *entity.Order) {
	for _, it := range o.Items {
		x := item{Name: it.ProductName, Label: it.VariantLabel, Qty: it.Quantity, Total: rupiah(it.LineTotal)}
		if it.ImageURL != nil {
			x.ImageURL = *it.ImageURL
		}
		v.Items = append(v.Items, x)
	}
}

// goods is the items with what they add up to.
func (v *view) goods(l lang, o *entity.Order) {
	v.items(o)
	v.Totals = append(v.Totals, row{"Subtotal", rupiah(o.Subtotal)})
	if !o.IsPickup() {
		v.Totals = append(v.Totals, row{l.t("Ongkos kirim", "Delivery"), rupiah(o.ShippingCost)})
	}
	if off := o.Discount.Sub(o.UniqueCode); off.IsPositive() {
		v.Totals = append(v.Totals, row{l.t("Potongan", "Discount"), rupiah(off.Neg())})
	}
	if o.UniqueCode.IsPositive() {
		v.Totals = append(v.Totals, row{l.t("Kode unik", "Unique code"), rupiah(o.UniqueCode.Neg())})
	}
	v.Total = &row{"Total", rupiah(o.Total)}
}

func courier(o *entity.Order) string {
	return strings.TrimSpace(o.CourierName + " " + o.ServiceName)
}

// grouped writes a long number in fours, as the order page does.
func grouped(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 && i%4 == 0 {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}
