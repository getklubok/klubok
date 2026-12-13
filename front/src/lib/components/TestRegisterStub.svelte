<script lang="ts">
    let { onSuccess }: { onSuccess?: (isRegister?: boolean) => void } = $props();
</script>

<div class="register-stub">
    <button class="register-success" type="button" onclick={() => onSuccess?.(true)}>Зарегистрироваться</button>
</div>
