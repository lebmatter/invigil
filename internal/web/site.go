package web

import (
	"fmt"
	"html/template"
	"regexp"
)

var hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// themeCSS overrides the theme's indigo with the site's accent colour
// (Admin > Settings > App). Dark pages get a lighter mix of it, so text in
// that colour keeps its contrast on a dark background. Empty when no accent
// is set. The colour was checked when it was saved and is checked again
// here, since it is written into a style element.
func themeCSS(accent string) template.CSS {
	if !hexColorRe.MatchString(accent) {
		return ""
	}
	dark := fmt.Sprintf("color-mix(in oklab, %s 62%%, white)", accent)
	return template.CSS(fmt.Sprintf(`:root {
  --brand-indigo: light-dark(%[1]s, %[2]s);
  --primary: light-dark(%[1]s, %[2]s);
  --ring: light-dark(%[1]s, %[2]s);
  --brand-tint: light-dark(color-mix(in oklab, %[1]s 10%%, white), color-mix(in oklab, %[1]s 28%%, #0E0D1F));
  --accent: light-dark(color-mix(in oklab, %[1]s 12%%, white), color-mix(in oklab, %[1]s 30%%, #0E0D1F));
  --secondary: light-dark(color-mix(in oklab, %[1]s 10%%, white), color-mix(in oklab, %[1]s 22%%, #0E0D1F));
  --bs-primary: %[1]s;
  --bs-link-color: %[1]s;
}`, accent, dark))
}
