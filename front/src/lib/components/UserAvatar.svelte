<script lang="ts">
    import { getAvatarUrl } from '../Api';
    import avatarColor from '../services/avatarColor';

    interface Props {
        id: string;
        name: string;
        size?: number;
        marginLeft?: number;
        version?: number;
    }

    let { id, name, size = 30, marginLeft = 0, version = 0 }: Props = $props();

    const initial = $derived(name.charAt(0).toUpperCase());
    const src = $derived(getAvatarUrl(id, version));

    // Битая картинка заменяется прозрачной, чтобы был виден цветной кружок с инициалом.
    const transparentPixel = 'data:image/gif;base64,R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw==';

    function hideBrokenImage(event: Event) {
        (event.currentTarget as HTMLImageElement).src = transparentPixel;
    }
</script>

<div
    class="user-avatar"
    style="width: {size}px; height: {size}px; margin-left: {marginLeft}px; font-size: {size *
        0.45}px; background-color: {avatarColor(name)};"
    title={name}
>
    <img {src} alt="" onerror={hideBrokenImage} />
    <span>{initial}</span>
</div>

<style>
    .user-avatar {
        position: relative;
        border-radius: 50%;
        color: white;
        display: flex;
        align-items: center;
        justify-content: center;
        font-weight: bold;
        border: 2px solid white;
        transition: margin-left 0.2s ease;
        cursor: pointer;
        overflow: hidden;
        flex: none;
    }

    .user-avatar img {
        position: absolute;
        inset: 0;
        width: 100%;
        height: 100%;
        object-fit: cover;
    }
</style>
