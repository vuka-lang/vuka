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

const props = defineProps<{ html?: string; token: string; page: string; runtime: Runtime; assets?: string }>();

const host = ref<HTMLElement>();
let loading: Promise<Vuka> | undefined;
let run = 0;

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

// The page's own head tags (the kit's stylesheet) join the document's; a
// full load already has them, from the server.
function key(el: Element) {
    return el.tagName + (el.getAttribute('href') || el.getAttribute('src') || el.outerHTML);
}

function adopt(markup?: string) {
    if (!markup) return;
    const template = document.createElement('template');
    template.innerHTML = markup;
    const have = new Set(Array.from(document.head.children, key));
    for (const el of Array.from(template.content.children)) {
        if (have.has(key(el))) continue;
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

// A full load has the page's markup from the server, in this container, and
// its page object leaves the markup out: Vue hydrates the container and
// leaves its children alone, so the runtime starts on the elements already
// painted. Any other time the container is new and empty (a visit, or an
// app that mounts fresh over the server's markup) and gets the markup; so
// does a container whose page changed. A page restored from history has no
// markup in its stored page object and a new, empty container: it asks the
// server for the page again. Either way the runtime starts once per page
// shown.
async function mount(fill: boolean) {
    const el = host.value;
    if (!el) return;
    const mine = ++run;
    if (fill || !el.hasChildNodes()) {
        if (props.html === undefined) {
            router.reload({ preserveScroll: true, preserveState: true });
            return;
        }
        el.innerHTML = props.html;
    }
    adopt(props.assets);
    const vuka = await runtime();
    if (mine !== run || host.value !== el) return;
    vuka.attach(el, {
        token: props.token,
        parts: props.runtime.attrs['data-vk-parts'],
        visit: (href, { replace, patch }) => router.visit(href, { replace, preserveScroll: patch }),
        reload: () => router.reload(),
    });
}

function unmount() {
    run++;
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

onMounted(() => mount(false));
onBeforeUnmount(unmount);
watch(
    () => [props.token, props.html],
    () => {
        unmount();
        void mount(true);
    },
    { flush: 'post' },
);
</script>

<template>
    <div ref="host" :data-vuka-page="page" @click.capture="click" />
</template>
