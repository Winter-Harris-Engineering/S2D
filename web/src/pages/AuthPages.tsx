import { Alert, Anchor, Button, Center, Code, Container, Paper, PasswordInput, Stack, Text, TextInput, ThemeIcon, Title } from '@mantine/core';
import { useForm } from '@mantine/form';
import { IconAlertCircle, IconLock, IconSparkles } from '@tabler/icons-react';
import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useAuth } from '../auth';
import { MicrosoftSignIn } from '../components/MicrosoftSignIn';

function AuthFrame({ children, eyebrow, title, description }: { children: React.ReactNode; eyebrow: string; title: string; description?: string }) {
  return (
    <div className="auth-canvas">
      <Container size={460} w="100%">
        <Center mb="xl">
          <ThemeIcon size={52} radius={16} variant="gradient" gradient={{ from: 'violet', to: 'cyan' }}><IconSparkles size={27} /></ThemeIcon>
        </Center>
        <Text ta="center" tt="uppercase" fw={700} c="violet" size="xs" className="eyebrow">{eyebrow}</Text>
        <Title ta="center" mt={6}>{title}</Title>
        {description && <Text ta="center" c="dimmed" mt="sm">{description}</Text>}
        <Paper mt="xl" withBorder shadow="xl" radius="lg" p={{ base: 'lg', sm: 'xl' }}>{children}</Paper>
      </Container>
    </div>
  );
}

export function SetupPage() {
  const auth = useAuth();
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const form = useForm({
    initialValues: { setupToken: '', displayName: '', email: '', password: '', confirmPassword: '' },
    validate: {
      setupToken: (value) => value.trim() ? null : 'Enter the setup token from the server log',
      displayName: (value) => value.trim().length < 2 ? 'Enter your name' : null,
      email: (value) => /^\S+@\S+$/.test(value) ? null : 'Enter a valid email',
      password: (value) => value.length < 12 ? 'Use at least 12 characters' : null,
      confirmPassword: (value, values) => value !== values.password ? 'Passwords do not match' : null,
    },
  });
  const submit = form.onSubmit(async ({ confirmPassword: _, ...values }) => {
    setLoading(true); setError('');
    try { await auth.bootstrap(values); } catch (cause) { setError(cause instanceof Error ? cause.message : 'Setup failed'); } finally { setLoading(false); }
  });
  return (
    <AuthFrame eyebrow="First-time setup" title="Create the breakglass administrator" description="This account initializes your deployment and retains emergency administrative access.">
      <form onSubmit={submit}>
        <Stack>
          {error && <Alert color="red" icon={<IconAlertCircle size={18} />}>{error}</Alert>}
          <TextInput label="Setup token" description={<>Printed in the server log. With Docker Compose, run <Code>docker compose logs s2d</Code>.</>} autoComplete="off" spellCheck={false} {...form.getInputProps('setupToken')} />
          <TextInput label="Display name" placeholder="Alex Morgan" autoComplete="name" {...form.getInputProps('displayName')} />
          <TextInput label="Email" placeholder="alex@example.com" autoComplete="email" {...form.getInputProps('email')} />
          <PasswordInput label="Password" description="At least 12 characters" autoComplete="new-password" {...form.getInputProps('password')} />
          <PasswordInput label="Confirm password" autoComplete="new-password" {...form.getInputProps('confirmPassword')} />
          <Button type="submit" size="md" mt="sm" loading={loading} leftSection={<IconLock size={18} />}>Initialize s2d</Button>
        </Stack>
      </form>
    </AuthFrame>
  );
}

export function LoginPage({ returnTo }: { returnTo: string }) {
  const auth = useAuth();
  const navigate = useNavigate();
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const form = useForm({ initialValues: { email: '', password: '' } });
  const submit = form.onSubmit(async ({ email, password }) => {
    setLoading(true); setError('');
    try { await auth.login(email, password); navigate(returnTo === '/login' ? '/' : returnTo, { replace: true }); } catch (cause) { setError(cause instanceof Error ? cause.message : 'Sign in failed'); } finally { setLoading(false); }
  });
  return (
    <AuthFrame eyebrow="Welcome back" title="Sign in to your workspace">
      <Stack mb="md"><MicrosoftSignIn returnTo={returnTo} /></Stack>
      <form onSubmit={submit}>
        <Stack>
          {error && <Alert color="red" icon={<IconAlertCircle size={18} />}>{error}</Alert>}
          <TextInput label="Email" autoComplete="email" {...form.getInputProps('email')} />
          <PasswordInput label="Password" autoComplete="current-password" {...form.getInputProps('password')} />
          <Button type="submit" size="md" mt="sm" loading={loading}>Sign in</Button>
          <Text size="xs" c="dimmed" ta="center">CLI sign-in? Run <Anchor component="span" ff="monospace">s2d login</Anchor>.</Text>
        </Stack>
      </form>
    </AuthFrame>
  );
}
