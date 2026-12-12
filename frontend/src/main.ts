import { createApp } from 'vue'
import App from './App.vue'
import './style.css'
import { watchViewport } from './viewport'

watchViewport()
createApp(App).mount('#app')
