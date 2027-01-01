# Guía Anti-Quema de Cuota para Auditorías (`docs/prompts_auditoria/`)

## 1. Por qué se quemaba la ventana de 5 horas antes
1. **Bug en `scripts/disasm_pdb_handler.py` (ya corregido):** No tenía registrado `re/XelZone.exe` y fallaba también en `world --search`. Eso obligaba al agente a gastar 10–15 turnos improvisando parsers PE/PDB en Python y volcando ensamblador crudo al historial.
2. **Crecimiento cuadrático de contexto:** Cada turno re-envía toda la conversación. Leer en crudo `docs/Servicios/*.md` (27.500 líneas), `database/procedures_character.sql` (16.057 líneas), `handler.go` (5.731 líneas) o `re/client/Fiesta.bin.asm` (128 MB) inflaba el contexto a >150k tokens y hacía que 40 turnos consumieran ~6–10 millones de tokens.
3. **Problemas reportados en `Gemini Neon (Medium)`:** En picos de carga el pool de Neon Medium devuelve errores `HTTP 503 (UNAVAILABLE)` con reintentos automáticos que consumen ventana de 5 horas sin completar la respuesta, además de perder caché de prompt si pasa >60s entre turnos.
4. **Uso de `/goal` en auditorías de lectura:** `/goal` impide que el agente corte temprano; en una auditoría abierta multiplica los turnos hasta vaciar la cuota.

---

## 2. Qué Modelo Usar en Antigravity para Estas Auditorías

| Escenario | Modelo Recomendado | Por qué |
| :--- | :--- | :--- |
| **Auditoría completa de departamento + fixes complejos** | **`Orchestrator (Carbon)`** *(o `Orchestrator (Neon)` si Carbon está pesado)* | Usa el modelo frontera solo para planificar y juzgar diferencias ASM/PDB, y delega todas las lecturas, scripts y `go test` a **Gemini Helium** (muchísimo más liviano en cuota y 2x más rápido). |
| **Revisión profunda ASM / bugs de concurrencia o binarios** | **`Gemini Carbon (High)`** *(en un chat nuevo por prompt)* | Es el más preciso y evita los loops 503 de Neon Medium, **pero** consume más tokens de pensamiento por turno: usalo siempre con estos prompts optimizados (que resuelven el pre-flight en 1 turno con `audit_dept_fast.py`). |
| **Fixes puntuales, tests fallando o prompts quirúrgicos (`promt_quirurgico.txt`)** | **`Gemini Helium (High)`** | Rinde excelente en tareas acotadas, responde rapidísimo y estira la cuota de 5 horas entre 3x y 5x respecto a Carbon/Neon. |
| **Evitar por ahora en auditorías largas** | `Gemini Neon (Medium)` + `/goal` | Riesgo de reintentos `503` que drenan cuota sin entregar resultado. *(Si te pasó un corte por 503 sin salida, podés reportar los logs desde **Settings > Give Feedback**).* |

---

## 3. Reglas Operativas al Correr Cada `.txt`
1. **Un chat limpio nuevo por cada archivo `02`..`11`** (o usar `/compact` antes de pasar de la auditoría a la implementación de fixes si el reporte fue muy largo).
2. **Nunca anteponer `/goal` al prompt de auditoría.** Copiá y pegá el `.txt` directo.
3. En los 3 departamentos gigantes (`02_quests_escenarios_lua.txt`, `06_gremios_academia_torneos.txt` y `11_moderacion_gm_eventos_logs.txt`), si te queda poca cuota en la ventana de 5 horas, decile al pegar el prompt: *"Ejecutá solo el Alcance A"* y dejá el *Alcance B* para otro chat limpio.
