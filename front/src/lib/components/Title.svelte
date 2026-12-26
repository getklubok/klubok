<script lang="ts">
    import appVersion from '../version';
</script>

<div class="title">
    <img src="/logo.png" width="28" height="28" alt="" />
    <strong>Клубок</strong>
    <span class="version">v{appVersion}</span>
</div>

<style>
    .title {
        display: flex;
        align-items: center;
        gap: 6px;
        font-family: monospace;
        font-size: 20px;
    }

    .title img {
        display: block;
        border-radius: 50%;
    }

    .version {
        font-family: monospace;
        font-size: 13px;
        color: #4caf50;
    }
</style>
