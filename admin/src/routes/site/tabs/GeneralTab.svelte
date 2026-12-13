<script lang="ts">
  import { t, LOCALES } from '$lib/i18n/index.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import Input from '$lib/components/ui/Input.svelte';
  import MediaUrlInput from '$lib/components/media/MediaUrlInput.svelte';
  import ConfigLockBadge from '$lib/components/ui/ConfigLockBadge.svelte';

  let {
    settings = $bindable<Record<string, string>>({}),
    shippingFlatRate = $bindable(''),
    shippingFreeAbove = $bindable(''),
    locks = {},
    saving = false,
    onsubmit,
  }: {
    settings: Record<string, string>;
    shippingFlatRate?: string;
    shippingFreeAbove?: string;
    /** Setting key -> tier pinning it; a locked field is read-only. */
    locks?: Record<string, string>;
    saving: boolean;
    onsubmit: (e: SubmitEvent) => void;
  } = $props();

  const isLocked = (key: string) => Boolean(locks[key]);
</script>

<form {onsubmit} class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-6">
  <div class="space-y-4">
    <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div>
        <label for="site-name" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.general.name')}{#if isLocked('site.name')}<ConfigLockBadge source={locks['site.name']} />{/if}</label>
        <Input id="site-name" type="text" bind:value={settings['site.name']} placeholder={t('site.general.namePlaceholder')} locked={isLocked('site.name')} />
      </div>
      <div>
        <label for="site-title" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.general.title')}{#if isLocked('site.title')}<ConfigLockBadge source={locks['site.title']} />{/if}</label>
        <Input id="site-title" type="text" bind:value={settings['site.title']} placeholder={t('site.general.titlePlaceholder')} locked={isLocked('site.title')} />
      </div>
    </div>

    <div>
      <label for="site-desc" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.general.description')}{#if isLocked('site.description')}<ConfigLockBadge source={locks['site.description']} />{/if}</label>
      <Input id="site-desc" type="text" bind:value={settings['site.description']} placeholder={t('site.descPlaceholder')} locked={isLocked('site.description')} />
    </div>

    <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div>
        <label for="home-path" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.general.homePath')}{#if isLocked('site.home_path')}<ConfigLockBadge source={locks['site.home_path']} />{/if}</label>
        <Input id="home-path" type="text" bind:value={settings['site.home_path']} placeholder="/" required locked={isLocked('site.home_path')} />
      </div>
      <div>
        <label for="site-logo-url" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.general.logo')}{#if isLocked('appearance.logo_url')}<ConfigLockBadge source={locks['appearance.logo_url']} />{/if}</label>
        <MediaUrlInput id="site-logo-url" bind:value={settings['appearance.logo_url']} placeholder={t('site.general.logoPlaceholder')} locked={isLocked('appearance.logo_url')} />
      </div>
    </div>

    <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div>
        <label for="favicon-url" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.general.favicon')}{#if isLocked('appearance.favicon_url')}<ConfigLockBadge source={locks['appearance.favicon_url']} />{/if}</label>
        <MediaUrlInput id="favicon-url" bind:value={settings['appearance.favicon_url']} placeholder={t('site.general.faviconPlaceholder')} locked={isLocked('appearance.favicon_url')} />
      </div>
      <div>
        <label for="social-img" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.general.socialImage')}{#if isLocked('appearance.social_image_url')}<ConfigLockBadge source={locks['appearance.social_image_url']} />{/if}</label>
        <MediaUrlInput id="social-img" bind:value={settings['appearance.social_image_url']} placeholder={t('site.general.socialImagePlaceholder')} locked={isLocked('appearance.social_image_url')} />
      </div>
    </div>

    <div>
      <label for="admin-default-locale" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('language.project')}{#if isLocked('admin.default_locale')}<ConfigLockBadge source={locks['admin.default_locale']} />{/if}</label>
      <select
        id="admin-default-locale"
        disabled={isLocked('admin.default_locale')}
        bind:value={settings['admin.default_locale']}
        class="h-9 w-full max-w-xs rounded-md border border-input bg-background px-3 text-sm text-foreground"
      >
        <option value="">{t('language.auto')}</option>
        {#each LOCALES as loc}
          <option value={loc.code}>{loc.nativeName}</option>
        {/each}
      </select>
      <p class="text-[11px] text-muted-foreground mt-1">{t('language.projectHelp')}</p>
    </div>
  </div>

  <!-- Commerce Shipping Fees (available for both custom and built-in storefronts) -->
  {#if schema.modules?.commerce === true}
  <div class="space-y-4 rounded-lg border border-border p-4">
    <div>
      <p class="text-xs font-semibold text-foreground">{t('site.shipping.title')}</p>
      <p class="text-[11px] text-muted-foreground mt-0.5">{t('site.shipping.help')}</p>
    </div>
    <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div>
        <label for="shipping-flat-rate" class="block text-xs font-medium text-foreground mb-1">{t('site.shipping.flatRate')}</label>
        <Input id="shipping-flat-rate" type="text" inputmode="decimal" bind:value={shippingFlatRate} placeholder="160" />
        <p class="text-[11px] text-muted-foreground mt-1">{t('site.shipping.flatRateHelp')}</p>
      </div>
      <div>
        <label for="shipping-free-above" class="block text-xs font-medium text-foreground mb-1">{t('site.shipping.freeAbove')}</label>
        <Input id="shipping-free-above" type="text" inputmode="decimal" bind:value={shippingFreeAbove} placeholder="2500" />
        <p class="text-[11px] text-muted-foreground mt-1">{t('site.shipping.freeAboveHelp')}</p>
      </div>
    </div>
  </div>
  {/if}

  <!-- Storefront & Campaign Controls (only shown for built-in commerce storefront) -->
  {#if schema.modules?.commerce === true && !schema.externalStorefront}
  <div class="space-y-4 rounded-lg border border-border p-4">
    <div>
      <p class="text-xs font-semibold text-foreground">{t('site.storefront.title')}</p>
      <p class="text-[11px] text-muted-foreground mt-0.5">{t('site.storefront.help')}</p>
    </div>

    <div>
      <label for="sf-announcement" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.announcement')}{#if isLocked('storefront.announcement_bar')}<ConfigLockBadge source={locks['storefront.announcement_bar']} />{/if}</label>
      <textarea
        id="sf-announcement"
        disabled={isLocked('storefront.announcement_bar')}
        rows={3}
        bind:value={settings['storefront.announcement_bar']}
        placeholder={t('site.storefront.announcementPlaceholder')}
        class="w-full rounded-md border border-input bg-background px-3 py-2 text-sm text-foreground focus:outline-none focus:ring-1 focus:ring-ring shadow-xs"
      ></textarea>
      <p class="text-[11px] text-muted-foreground mt-1">{t('site.storefront.announcementHelp')}</p>
    </div>

    <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
      <div>
        <label for="sf-whatsapp" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.whatsapp')}{#if isLocked('storefront.whatsapp_number')}<ConfigLockBadge source={locks['storefront.whatsapp_number']} />{/if}</label>
        <Input id="sf-whatsapp" type="tel" bind:value={settings['storefront.whatsapp_number']} placeholder="+90 555 000 00 00" locked={isLocked('storefront.whatsapp_number')} />
      </div>
      <div>
        <label for="sf-tagline" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.footerTagline')}{#if isLocked('storefront.footer_tagline')}<ConfigLockBadge source={locks['storefront.footer_tagline']} />{/if}</label>
        <Input id="sf-tagline" type="text" bind:value={settings['storefront.footer_tagline']} placeholder={t('site.storefront.footerTaglinePlaceholder')} locked={isLocked('storefront.footer_tagline')} />
      </div>
    </div>

    <div class="space-y-3 pt-2 border-t border-border">
      <p class="text-xs font-medium text-foreground">{t('site.storefront.heroTitleSection')}</p>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <label for="sf-hero-eyebrow" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.heroEyebrow')}{#if isLocked('storefront.hero_eyebrow')}<ConfigLockBadge source={locks['storefront.hero_eyebrow']} />{/if}</label>
          <Input id="sf-hero-eyebrow" type="text" bind:value={settings['storefront.hero_eyebrow']} placeholder={t('site.general.namePlaceholder')} locked={isLocked('storefront.hero_eyebrow')} />
        </div>
        <div>
          <label for="sf-hero-title" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.heroTitle')}{#if isLocked('storefront.hero_title')}<ConfigLockBadge source={locks['storefront.hero_title']} />{/if}</label>
          <Input id="sf-hero-title" type="text" bind:value={settings['storefront.hero_title']} placeholder={t('site.storefront.heroTitlePlaceholder')} locked={isLocked('storefront.hero_title')} />
        </div>
      </div>
      <div>
        <label for="sf-hero-sub" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.heroSubtitle')}{#if isLocked('storefront.hero_subtitle')}<ConfigLockBadge source={locks['storefront.hero_subtitle']} />{/if}</label>
        <Input id="sf-hero-sub" type="text" bind:value={settings['storefront.hero_subtitle']} placeholder={t('site.storefront.heroSubtitlePlaceholder')} locked={isLocked('storefront.hero_subtitle')} />
      </div>
      <div>
        <label for="sf-hero-img" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.heroImage')}{#if isLocked('storefront.hero_image_url')}<ConfigLockBadge source={locks['storefront.hero_image_url']} />{/if}</label>
        <MediaUrlInput id="sf-hero-img" bind:value={settings['storefront.hero_image_url']} placeholder="/media/hero.jpg" locked={isLocked('storefront.hero_image_url')} />
      </div>
      <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div>
          <label for="sf-hero-cta" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.heroCtaLabel')}{#if isLocked('storefront.hero_cta_label')}<ConfigLockBadge source={locks['storefront.hero_cta_label']} />{/if}</label>
          <Input id="sf-hero-cta" type="text" bind:value={settings['storefront.hero_cta_label']} placeholder={t('site.storefront.heroCtaPlaceholder')} locked={isLocked('storefront.hero_cta_label')} />
        </div>
        <div>
          <label for="sf-hero-href" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('site.storefront.heroCtaHref')}{#if isLocked('storefront.hero_cta_href')}<ConfigLockBadge source={locks['storefront.hero_cta_href']} />{/if}</label>
          <Input id="sf-hero-href" type="text" bind:value={settings['storefront.hero_cta_href']} placeholder="/products" locked={isLocked('storefront.hero_cta_href')} />
        </div>
      </div>
    </div>
  </div>
  {/if}

  <!-- Admin Panel Branding -->
  <div class="space-y-3 rounded-lg border border-border p-4">
    <p class="text-xs font-semibold text-foreground">{t('brand.title')}</p>
    <p class="text-[11px] text-muted-foreground">{t('brand.help')}</p>
    <div>
      <label for="brand-name" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('brand.name')}{#if isLocked('admin.brand_name')}<ConfigLockBadge source={locks['admin.brand_name']} />{/if}</label>
      <Input id="brand-name" type="text" bind:value={settings['admin.brand_name']} placeholder="HydroGo" maxlength={60} locked={isLocked('admin.brand_name')} />
    </div>
    <div>
      <label for="brand-logo" class="text-xs font-medium text-foreground mb-1 flex items-center gap-1.5">{t('brand.logo')}{#if isLocked('admin.brand_logo_url')}<ConfigLockBadge source={locks['admin.brand_logo_url']} />{/if}</label>
      <MediaUrlInput id="brand-logo" bind:value={settings['admin.brand_logo_url']} placeholder="https://..." locked={isLocked('admin.brand_logo_url')} />
    </div>
    <div class="flex items-center gap-3">
      <label for="brand-color" class="text-xs font-medium text-foreground flex items-center gap-1.5">{t('brand.color')}{#if isLocked('admin.brand_color')}<ConfigLockBadge source={locks['admin.brand_color']} />{/if}</label>
      <input
        id="brand-color"
        type="color"
        disabled={isLocked('admin.brand_color')}
        value={settings['admin.brand_color'] || '#18181b'}
        oninput={(e) => (settings['admin.brand_color'] = e.currentTarget.value)}
        class="h-8 w-12 cursor-pointer rounded border border-input bg-background"
      />
      <Button type="button" variant="outline" size="sm" disabled={isLocked('admin.brand_color')} onclick={() => (settings['admin.brand_color'] = '')}>{t('brand.reset')}</Button>
    </div>
  </div>

  <div class="pt-3 border-t border-border flex justify-end">
    <Button type="submit" disabled={saving}>{saving ? t('common.saving') : t('site.general.save')}</Button>
  </div>
</form>
