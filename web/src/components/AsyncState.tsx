import { Alert, Button, Group, Text } from '@mantine/core';

export function AsyncError({ title, detail, onRetry }: { title: string; detail: string; onRetry(): void }) {
  return <Alert color="red" title={title}>
    <Group justify="space-between" align="center">
      <Text size="sm">{detail}</Text>
      <Button size="xs" variant="light" color="red" onClick={onRetry}>Try again</Button>
    </Group>
  </Alert>;
}
