📈 CALIDAD: Fiabilidad=C Seguridad=A Mantenibilidad=A
🚦 Quality Gate: PASSED

### 🟠 [Mayor · Bug] missing-validation · F-001

El separador no escapa las comillas dentro de un campo

📍 Ubicación: src/export/csv.ts:18-21

💭 Por qué: src/export/csv.ts:19 une los campos con comas sin escapar comillas.

💡 Sugerencia: Duplicar las comillas y envolver el campo.

🎯 Confianza: 85/100

---

## 🗒️ Notas
- El ticket no menciona el formato de fechas.

## VERIFICACIÓN DE CRITERIOS DE ACEPTACIÓN

### AC-1: El usuario puede descargar la tabla como CSV
Veredicto: cumple
Evidencia: src/export/csv.ts:5-30 — toCsv arma el archivo y el botón lo descarga.
🎯 Confianza: 85/100

### AC-2: El archivo abre bien en Excel
Veredicto: no verificable
Evidencia: sin evidencia en el diff
🎯 Confianza: 70/100

## VEREDICTO DE COBERTURA

Relevancia: corresponde — El ticket pide exportar a CSV y el diff agrega el exportador.
Cobertura: incompleta
Faltante: nada
Fuera de alcance: nada
Resumen: El exportador está, falta probarlo en Excel.
