# References to the v4 `cname` attribute, which v5 removed. Its value was the
# tunnel ID plus a fixed suffix.

resource "vault_generic_secret" "tunnel_hostname" {
  path = "secret/tunnels/hostname"

  data_json = jsonencode({
    hostname = "${cloudflare_zero_trust_tunnel_cloudflared.minimal.id}.cfargotunnel.com"
    origin   = "https://${cloudflare_zero_trust_tunnel_cloudflared.preferred_a.id}.cfargotunnel.com/"
  })
}
