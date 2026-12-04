export interface Session {
  user?: { name: string; email: string };
  token: string;
}

export function displayName(session: Session): string {
  if (!session.user) return "invitado";
  return session.user.name;
}
