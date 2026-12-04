📈 CALIDAD: Fiabilidad=C Seguridad=D Mantenibilidad=B
🚦 Quality Gate: FAILED

### 🚨 [Crítico · Vulnerabilidad] sql-injection · F-001

El id del usuario se concatena en la consulta SQL

📍 Ubicación: src/api/users.ts:12-14

💭 Por qué: src/api/users.ts:12 arma la consulta con el parámetro de la ruta sin parametrizar. Cualquiera puede leer otras filas.

💡 Sugerencia: Usar una consulta parametrizada.

🛠️ Ejemplo de solución:
```ts
db.query("SELECT * FROM users WHERE id = $1", [id]);
```

🎯 Confianza: 95/100

---

### 🟠 [Mayor · Bug] null-dereference · F-002

user puede ser null cuando la sesión expiró

📍 Ubicación: src/auth/session.ts:22

💭 Por qué: src/auth/session.ts:22 lee user.id sin comprobar el resultado de findUser.

💡 Sugerencia: Devolver 401 cuando findUser no encuentra al usuario.

🎯 Confianza: 80/100

---

### 🟡 [Menor · Code Smell] leftover-debug · F-003

Queda un console.log con el token de sesión

📍 Ubicación: src/auth/session.ts:40

💭 Por qué: src/auth/session.ts:40 imprime el token en la consola del servidor.

💡 Sugerencia: Quitar la línea.

🎯 Confianza: 90/100

---

## 👍 Lo que está bien
- Los tests nuevos cubren el caso del usuario borrado.

## 🗒️ Notas
- 2 hallazgo(s) quedaron por debajo del umbral del nivel «completo» y no se muestran.
