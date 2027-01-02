# Changelog (español)

Las mismas secciones `## X.Y.Z` del `CHANGELOG.md`, en español. Las notas nuevas van en una sección `## Unreleased`
arriba, que el workflow de release renombra a la versión (ADR 0225 del GMKeep). Las versiones anteriores a la 0.12.0
solo están en portugués.

## 0.19.0

- La lectura guarda la vida del enemigo también cuando varios golpes caen juntos, para que GMKeep diga con más certeza por qué un engage no mató.

## 0.18.0

- Durante la lectura, el cliente ya no envía loot, muertes ni conteos: todo va junto cuando la lectura termina.
- El cliente informa quién está en tu grupo durante la pelea, para que GMKeep analice cada engage del grupo del caller.
- Las lecturas de ZvZ recientes, con la captura aún en el PC, se reenvían una vez con esa información.

## 0.17.1

- Corrección: la lectura automática se abre desde una carpeta protegida de Windows que otros programas del PC no pueden modificar.
- Corrección: el icono junto al reloj también aparece cuando la lectura automática se abre antes que la barra de tareas de Windows.

## 0.17.0

- La actualización automática solo instala versiones firmadas por GMKeep: un archivo cambiado en GitHub se rechaza.
- Corrección: el cliente solo se conecta a GMKeep por conexión segura (https).

## 0.16.0

- El cliente le indica a GMKeep en qué servidor de Albion estás; una lectura de un servidor distinto al del gremio se descarta con un aviso.
- El vigía ahora se llama lectura automática, como en el sitio.

## 0.15.1

- Corrección: la lectura del cofre del gremio sigue lo que entra y sale de la pestaña mientras está abierta; antes
  solo contaba lo que había al abrirla.

## 0.15.0

- El cliente envía las habilidades (Q, W, E, R, D y F) de quien muere en la pelea, para que GMKeep las muestre en la
  muerte del killboard y del regear y avise cuando son distintas de la build.

## 0.14.0

- El vigía ya no lee los cofres de la guild solo: los cofres se leen solo con el botón del sitio ("Leer cofres ahora"
  y "Leer el cofre ahora").

## 0.13.3

- Corrección: el "Descargar" del sitio siempre baja el cliente con el mismo nombre, `gmkeep-client.exe`, en vez de un
  archivo con el número de versión.

## 0.13.2

- Corrección: el vigía vuelve a crear su tarea de inicio con Windows, que la 0.13.1 no lograba registrar.

## 0.13.1

- Corrección: el vigía crea su tarea de inicio con Windows de otra forma y solo cuando falta; la forma anterior hacía que
  Windows Defender bloqueara el cliente.

## 0.13.0

- Con el vigía activo, tu Tablero del Destino y la plata de tus bancos llegan solos a la pantalla Specs de GMKeep.
- Con el vigía activo, las pestañas de cofre del gremio vinculadas a un bien en Finanzas se actualizan solas al abrirlas.
- Con el vigía activo, abrir la ventana de la temporada del gremio en el juego actualiza la pantalla Temporada de GMKeep.
- El meter ahora llega a GMKeep solo al final de la lectura, con todo lo demás.

## 0.12.0

- Después de actualizar, el aviso "GMKeep actualizado" muestra las dos primeras novedades de la versión. Haz clic en el
  aviso para verlas todas en el sitio.
