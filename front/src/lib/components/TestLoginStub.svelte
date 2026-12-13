<script lang="ts">
    let { onSuccess }: { onSuccess?: (isRegister?: boolean) => void } = $props();
</script>

<div class="login-stub">
    <button class="login-success" type="button" onclick={() => onSuccess?.()}>Войти</button>
</div>
