import { Alert, Button, Card, Center, Code, Stack, Text, TextInput, ThemeIcon, Title } from '@mantine/core';
import { IconCircleCheck, IconDeviceDesktop, IconShieldCheck } from '@tabler/icons-react';
import { useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { api, jsonBody } from '../api';

export function DevicePage() {
  const [params] = useSearchParams();
  const [code, setCode] = useState(params.get('code') ?? '');
  const [approved, setApproved] = useState(false);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const approve = async () => {
    setLoading(true); setError('');
    try { await api('/auth/device/approve', { method: 'POST', ...jsonBody({ userCode: code }) }); setApproved(true); } catch (cause) { setError(cause instanceof Error ? cause.message : 'Approval failed'); } finally { setLoading(false); }
  };
  return (
    <Center mih="70vh">
      <Card withBorder radius="lg" shadow="sm" p="xl" maw={470} w="100%">
        <Stack align="center" ta="center">
          <ThemeIcon size={58} radius="xl" variant="light" color={approved ? 'teal' : 'violet'}>{approved ? <IconCircleCheck size={30} /> : <IconDeviceDesktop size={30} />}</ThemeIcon>
          <Title order={2}>{approved ? 'Device authorized' : 'Authorize the CLI'}</Title>
          <Text c="dimmed">{approved ? 'You can return to your terminal. This code cannot be used again.' : 'Confirm the code shown in your terminal. Only approve a device you initiated.'}</Text>
          {approved ? <Code p="sm">Safe to close this window</Code> : <>
            {error && <Alert color="red" w="100%">{error}</Alert>}
            <TextInput w="100%" label="Device code" value={code} onChange={(event) => setCode(event.currentTarget.value.toUpperCase())} placeholder="ABCD-2345" styles={{ input: { textAlign: 'center', letterSpacing: '0.18em', fontFamily: 'monospace' } }} />
            <Button w="100%" size="md" onClick={() => void approve()} disabled={!code.trim()} loading={loading} leftSection={<IconShieldCheck size={18} />}>Authorize device</Button>
          </>}
        </Stack>
      </Card>
    </Center>
  );
}
