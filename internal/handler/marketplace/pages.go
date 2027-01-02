package marketplace

import (
	"strconv"
	"strings"

	"sa-ecommerce/server/internal/handler/sandboxpage"
)

func cut(s string) (a, b int64, ok bool) {
	x, y, ok := strings.Cut(s, "/")
	if !ok {
		return 0, 0, false
	}
	a, err1 := strconv.ParseInt(x, 10, 64)
	b, err2 := strconv.ParseInt(y, 10, 64)
	return a, b, err1 == nil && err2 == nil
}

var authTpl = sandboxpage.Parse("Simulator Shopee", `
<div class="banner">Simulator Shopee, hanya untuk uji coba. Tidak tersambung ke Shopee.</div>
<div class="card"><h1>Hubungkan Toko Simulasi</h1>
<p class="muted">Di Shopee asli, di sini pemilik toko masuk lalu mengizinkan aplikasi membaca pesanan dan mengatur stok.</p>
<form method="post"><input type="hidden" name="redirect_uri" value="{{.Redirect}}"><input type="hidden" name="state" value="{{.State}}">
<button class="primary">Izinkan</button></form></div>`)

var simTpl = sandboxpage.Parse("Simulator Shopee", `
<style>select{width:100%;min-height:2.75rem;padding:.5rem .75rem;border:1px solid #d4d4d8;border-radius:.75rem;font:inherit;background:#fff}
.field{margin-top:.75rem}.check{display:flex;gap:.5rem;align-items:center;font-weight:400;margin:.75rem 0 0}.check input{width:auto;min-height:0}
.head{display:flex;justify-content:space-between;gap:1rem;align-items:baseline}.head strong{overflow-wrap:anywhere}</style>
<div class="banner">Simulator Shopee, hanya untuk uji coba. Setiap perubahan dikirim ke toko seperti yang dilakukan Shopee.</div>
<div class="card"><h1>Beli sebagai pembeli Shopee</h1>
<form method="post">
<div class="field"><label for="product">Produk</label><select id="product" name="product">
{{range .Choices}}<option value="{{.Value}}">{{.Label}} · Rp {{.Price}} · stok {{.Stock}}</option>{{end}}</select></div>
<div class="row field"><div style="flex:1"><label for="qty">Jumlah</label><input id="qty" name="qty" type="number" min="1" max="1000" value="1" required></div>
<div style="flex:1"><label for="off">Diskon penjual (%)</label><input id="off" name="off" type="number" min="0" max="90" value="0" required></div></div>
<div class="field"><label for="shipping">Ongkir ditanggung penjual (Rp)</label><input id="shipping" name="shipping" type="number" min="0" max="1000000" value="0" required></div>
<label class="check"><input type="checkbox" name="affiliate" value="1"> Lewat tautan afiliasi (komisi 5%)</label>
<label class="check"><input type="checkbox" name="unpaid" value="1"> Belum dibayar</label>
<button class="primary">Buat pesanan</button></form></div>
<div class="card"><div class="head"><h1>Saldo penjual</h1><strong>Rp {{.Balance}}</strong></div>
<form method="post"><div class="row field"><div style="flex:1"><label for="move">Kejadian</label><select id="move" name="move">
<option value="ads">Bayar iklan</option><option value="withdraw">Tarik saldo ke bank</option><option value="withdraw_cancel">Penarikan terakhir batal</option>
<option value="affiliate">Komisi afiliasi susulan</option><option value="penalty">Potongan setelah cair</option><option value="bonus">Kompensasi dari Shopee</option>
<option value="loan">Jenis yang belum dikenal</option></select></div>
<div style="flex:1"><label for="amount">Jumlah (Rp)</label><input id="amount" name="amount" type="number" min="1" value="10000" required></div></div>
<button>Jalankan</button></form>
{{if .Moves}}<dl>{{range .Moves}}<div><dt>{{.Label}}<br><small>{{.At}}</small></dt><dd>Rp {{.Amount}}</dd></div>{{end}}</dl>{{end}}</div>
{{range .Orders}}<div class="card"><div class="head"><strong>{{.Number}}</strong><span class="muted">{{.Status}}</span></div>
<p class="muted">{{.Goods}}</p>
<dl><div><dt>Pembeli</dt><dd>{{.Buyer}}</dd></div><div><dt>Waktu</dt><dd>{{.At}}</dd></div><div><dt>Total</dt><dd>Rp {{.Total}}</dd></div>
{{if .Settled}}<div><dt>Cair ke penjual</dt><dd>Rp {{.Income}}</dd></div>{{end}}</dl>
{{$n := .Number}}{{range .Actions}}<form method="post"><input type="hidden" name="number" value="{{$n}}">
<button name="action" value="{{.Code}}">{{.Label}}</button></form>{{end}}</div>{{else}}
<div class="card"><p class="muted">Belum ada pesanan.</p></div>{{end}}`)
