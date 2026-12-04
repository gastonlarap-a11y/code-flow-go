export interface Session {
  user?: { name: string; email: string };
  token: string;
}

export function displayName(session: Session): string {
  return session.user.name.trim();
}
