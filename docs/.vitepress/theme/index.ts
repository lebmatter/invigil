import { h } from 'vue'
import DefaultTheme from 'vitepress/theme-without-fonts'
import Logo from './Logo.vue'
import './custom.css'

export default {
  extends: DefaultTheme,
  // The wordmark stands in for the site title in the header.
  Layout: () => h(DefaultTheme.Layout, null, { 'nav-bar-title-before': () => h(Logo) }),
}
