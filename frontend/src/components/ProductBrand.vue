<template>
  <span class="product-brand">
    <img :src="milkuLogo" alt="" width="28" height="28" />
    {{ PRODUCT_NAME }}
  </span>
</template>

<script setup lang="ts">
import milkuLogo from '@/assets/img/milku-logo.png'
import { PRODUCT_NAME } from '@/config/brand'
</script>

<style scoped>
.product-brand {
  display: inline-flex;
  align-items: center;
  gap: 0.4em;
  vertical-align: middle;
  font-family: var(--app-brand-font-family);
  white-space: nowrap;
}

.product-brand img {
  width: 1.35em;
  height: 1.35em;
  flex: none;
}
</style>
