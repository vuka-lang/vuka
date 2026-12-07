<script setup lang="ts">
import { router } from '@inertiajs/vue3';
import { onBeforeUnmount, onMounted, ref, watch } from 'vue';

interface Runtime {
    src: string;
    attrs: Record<string, string>;
}

interface Visit {
    replace?: boolean;
    patch?: boolean;
}

interface Vuka {
    attach(
        el: HTMLElement,
        options: { token: string; parts?: string; visit: (href: string, visit: Visit) => void; reload: () => void },
    ): void;
    detach(): void;
}

const props = defineProps<{ html: string; token: string; page: string; runtime: Runtime; assets?: string }>();

const host = ref<HTMLElement>();
let loading: Promise<Vuka> | undefined;

// The runtime's script loads once for the document, as a hosted one: it
// leaves the URL and the history to Inertia.
function runtime(): Promise<Vuka> {
    const loaded = (window as unknown as { vuka?: Vuka }).vuka;
    if (loaded?.attach) return Promise.resolve(loaded);
    loading ??= new Promise((resolve, reject) => {
        const script = document.createElement('script');
        script.src = props.runtime.src;
        for (const [name, value] of Object.entries(props.runtime.attrs)) script.setAttribute(name, value);
        script.setAttribute('data-vk-host', '');
        script.onload = () => resolve((window as unknown as { vuka: Vuka }).vuka);
        script.onerror = () => {
            loading = undefined;
            reject(new Error('vuka: the live runtime did not load'));
        };
        document.head.appendChild(script);
    });
    return loading;
}

// The page's own head tags (the kit's stylesheet) join the document's.
function adopt(markup?: string) {
    if (!markup) return;
    const template = document.createElement('template');
    template.innerHTML = markup;
    const have = new Set(Array.from(document.head.children, (el) => el.outerHTML));
    for (const el of Array.from(template.content.children)) {
        if (have.has(el.outerHTML)) continue;
        if (el.tagName !== 'SCRIPT') {
            document.head.appendChild(el);
            continue;
        }
        const script = document.createElement('script');
        for (const attr of Array.from(el.attributes)) script.setAttribute(attr.name, attr.value);
        script.textContent = el.textContent;
        document.head.appendChild(script);
    }
}

async function mount() {
    const el = host.value;
    if (!el) return;
    el.innerHTML = props.html;
    adopt(props.assets);
    const vuka = await runtime();
    if (host.value !== el) return;
    vuka.attach(el, {
        token: props.token,
        parts: props.runtime.attrs['data-vk-parts'],
        visit: (href, { replace, patch }) => router.visit(href, { replace, preserveScroll: patch }),
        reload: () => router.reload(),
    });
}

function unmount() {
    (window as unknown as { vuka?: Vuka }).vuka?.detach?.();
}

// A plain link in the page is an Inertia visit, to a vuka page or any
// other; data-vk-reload (or target, or download) leaves one to the browser.
function click(event: MouseEvent) {
    if (event.defaultPrevented || event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey)
        return;
    const link = (event.target as Element | null)?.closest?.('a[href]') as HTMLAnchorElement | null;
    if (
        !link ||
        (link.target && link.target !== '_self') ||
        link.hasAttribute('download') ||
        link.hasAttribute('data-vk-reload')
    )
        return;
    const url = new URL(link.href, location.href);
    if (
        url.origin !== location.origin ||
        (url.hash && url.pathname + url.search === location.pathname + location.search)
    )
        return;
    event.preventDefault();
    event.stopPropagation();
    router.visit(url.pathname + url.search + url.hash, { replace: link.hasAttribute('data-vk-replace') });
}

onMounted(mount);
onBeforeUnmount(unmount);
watch(
    () => [props.token, props.html],
    () => {
        unmount();
        void mount();
    },
    { flush: 'post' },
);
</script>

<template>
    <div ref="host" :data-vuka-page="page" @click.capture="click" />
</template>
