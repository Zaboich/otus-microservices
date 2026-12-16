# Решение ДЗ к lesson 15
Предварительные условия 
* OS Linux Ubuntu
* установлены kubectl minikube helm
* Установлен контроллер Ingress-nginx
```shell
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx/
helm repo update
helm --kube-context minikube install nginx ingress-nginx/ingress-nginx \
  -n ingress-nginx --create-namespace \
  --set controller.hostPort.enabled=true --set controller.service.type=NodePort
```
* в /etc/hosts добавлена запись
```  192.168.49.2  arch.homework```

## Сервис

Go 1.27: `net/http` и `database/sql` с драйвером pgx v5. Кроме pgx внешних зависимостей нет.
Сервис слушает порт 8000 и ходит в PostgreSQL через пул соединений.

| Метод и путь                   | Ответ                                                                            |
| ---                            | ---                                                                              |
| `POST /api/v1/user`            | 201, тело - созданный пользователь с `id`, заголовок `Location`                  |
| `GET /api/v1/user/{userId}`    | 200 с пользователем, 404 если его нет                                            |
| `PUT /api/v1/user/{userId}`    | 200 с обновлённым пользователем, 404 если его нет                                |
| `DELETE /api/v1/user/{userId}` | 204, 404 если его нет                                                            |
| `GET /health`                  | 200 `{"status": "OK"}`, liveness проба                                           |
| `GET /ready`                   | 200, если база доступна и таблица `users` существует, иначе 503; readiness проба |

Решения там, где swagger их не задаёт:

* В спецификации у `POST` описан только ответ `default`. Сервис отвечает 201 и возвращает созданного пользователя с присвоенным `id`.
* Все ошибки идут по схеме Error: `{"code": ..., "message": ...}`.
  * 400 - битый JSON, неизвестное поле, невалидное значение поля, нечисловой `userId`;
  * 404 - пользователь не найден;
  * 405 - метод не поддерживается, с заголовком `Allow`;
  * 409 - `username` уже занят, на колонке уникальное ограничение;
  * 500 - внутренняя ошибка, причина остаётся в логе.
* `username` обязателен при создании и не длиннее 256 символов. Остальные поля необязательны, как и в схеме User;
  `email` и `phone` проверяются, если переданы.
* В `PUT` поле `username` можно не передавать, тогда имя пользователя не меняется. В примере `PUT` самой
  спецификации его как раз нет.
* Неизвестное поле в теле - ошибка 400, чтобы опечатка вроде `first_name` не проходила молча.
* Операции списка в спецификации нет, поэтому её нет и в сервисе.

Readiness проверяет не только связь с базой, но и наличие таблицы `users`: пока миграции не применены,
под не получает трафик.


## Подготовка образа docker
Сервис управления пользователями RESTful CRUD для пользователей (создание, чтение, изменение, удаление) по swagger [user-service/api/openapi.yaml](./user-service/api/openapi.yaml)
Использованы Go 1.27 с библиотеками net/http + ServeMux, database/sql + pgx v5, log/slog

Multi-stage сборка: `golang:1.27-alpine` (компиляция) -> `alpine:3.24.2`.
Образ 25.9 МБ, процесс работает от пользователя `app` (uid 10001), файловая система только для чтения.

В образе лежат два бинарника: сам сервис и CLI [golang-migrate](https://github.com/golang-migrate/migrate) v4.20.1, собранный только с драйвером PostgreSQL. 
Рядом каталог `migrations` с SQL-файлами. Job миграций запускает `migrate` из этого же образа, поэтому миграции всегда едут вместе с версией сервиса.

```shell
make -C user-service image
minikube image load zaboich/user-service:amd64
```
`make image` выполняет `docker buildx build --platform linux/amd64 -t zaboich/user-service:amd64 --load .`


### Тесты
```shell
make -C user-service vet
make -C user-service test-integration
```

Makefile запускает утилиты Go в контейнере `golang:1.27-alpine`.
Цель `test-integration` поднимает временный `postgres:17-alpine`, применяет к нему миграции из каталога `migrations` и прогоняет юнит-тесты API вместе с интеграционными тестами хранилища:


Образ загружен в docker hub - `docker pull zaboich/user-service:amd64`

##  Helm-чарт

[user-service-chart/](user-service-chart/) ставит всё задание одной командой:
* PostgreSQL,
* Secret с паролями,
* ConfigMap,
* миграции,
* приложение
* Ingress.

```
user-service-chart/
  Chart.yaml                      зависимость от подчарта postgresql
  Chart.lock                      версия и контрольная сумма зависимости
  values.yaml
  charts/
    postgresql-18.12.34.tgz        подчарт Bitnami, лежит в репозитории
  templates/
    _helpers.tpl
    configmap.yaml
    deployment.yaml
    ingress.yaml
    migrate-job.yaml
    NOTES.txt
    secret.yaml
    service.yaml
    tests/
      test-connection.yaml         helm test
```

### Как устроен чарт
* [user-service-chart/values.yaml](./user-service-chart/values.yaml) - единственное место управления настройками
* **PostgreSQL** подчарт [bitnami/postgresql](https://github.com/bitnami/charts/tree/main/bitnami/postgresql)  18.12.34 (PostgreSQL 18.7.0). 
Его настройки в `values.yaml` те же, что в [user-service-chart/values.yaml](./user-service-chart/values.yaml) блок `postgresql` : standalone, digest образа, пользователь `app`, база `users`, PVC 1Gi. 
Зависимость зафиксирована в `Chart.lock`, архив подчарта лежит в `charts/`. 
* **Secret с паролями** создаёт сам чарт, [templates/secret.yaml](user-service-chart/templates/secret.yaml):
  ключи `postgres-password` (администратор) и `password` (пользователь приложения). 
Пароли генерируются при установке, в values и в git их нет. 
Подчарт получает этот Secret через `postgresql.auth.existingSecret`, а шаблон проверяет, что имя в values совпадает с именем создаваемого Secret.
Пароли можно задать при первой установке в cli:
  ```shell
  helm --kube-context minikube install user-service ./user-service-chart -n otus-microservices-15 --create-namespace \
    --set dbCredentials.adminPassword=... --set dbCredentials.userPassword=...
  ```

* **ConfigMap** берёт адрес базы, порт, имя базы и пользователя из значений подчарта, поэтому они заданы один раз и не расходятся с базой.
* **Миграции** применяет обычный Job `user-service-migrate-<номер ревизии>`. 
Job создаётся вместе с остальными ресурсами, его init-контейнер ждёт подключения к базе, затем запускается `migrate up`. Законченный Job удаляется через 10 минут.
* **Приложение** ждёт базу в таком же init-контейнере: без него поды падали бы в CrashLoopBackOff, пока PostgreSQL запускается. 
Readiness, как и в манифестах, проверяет наличие таблицы `users`, так что трафик идёт к подам только после миграций.
* Селектор Service требует метку `app.kubernetes.io/component: api`, которая есть только у подов Deployment.
* В Deployment есть аннотация `checksum/config` с суммой ConfigMap: при изменении настроек поды пересоздаются сами.
* `helm test` запускает под из образа сервиса и проверяет `/ready` через Service.

### Установка и запуск
Чарт устанавливается и запускается командами
```shell
helm lint user-service-chart

helm --kube-context minikube install user-service ./user-service-chart -n otus-microservices-15 --create-namespace --wait --timeout 5m
```
Вывод
```
NAME: user-service
LAST DEPLOYED: Wed Dec 16 15:46:12 2026
NAMESPACE: otus-microservices-15
STATUS: deployed
REVISION: 1
NOTES:
Сервис пользователей и его база данных установлены в namespace otus-microservices-15.
....
```
От пустого namespace до готового сервиса проходит около 20 секунд, из них примерно 15 занимает запуск PostgreSQL.

### Запуск тестов 
Набор тестов REST API сформирован в файле [otus-lesson15.postman_collection.json](./otus-lesson15.postman_collection.json).
Запуск тестов
```shell
docker run --rm --network host -v "$PWD":/etc/newman:Z docker.io/postman/newman:6-alpine run otus-lesson15.postman_collection.json
```
Вывод тестов сохранён в файле [newman-run.txt](./newman-run.txt)

Вручную можно выполнить команды 
```shell
curl -i -X POST -H 'Content-Type: application/json'   -d '{"username":"johndoe","firstName":"John","lastName":"Doe"}'   http://arch.homework/api/v1/user
```
Вывод
```
HTTP/1.1 201 Created
Date: Wed, 16 Dec 2026 12:55:11 GMT
Content-Type: application/json; charset=utf-8
Content-Length: 88
Connection: keep-alive
Location: /api/v1/user/4

{"id":4,"username":"johndoe","firstName":"John","lastName":"Doe","email":"","phone":""}
```
```shell
curl -i http://arch.homework/api/v1/user/4
```
```
HTTP/1.1 200 OK
Date: Wed, 16 Dec 2026 12:55:15 GMT
Content-Type: application/json; charset=utf-8
Content-Length: 88
Connection: keep-alive

{"id":4,"username":"johndoe","firstName":"John","lastName":"Doe","email":"","phone":""}
```

### Пароли и данные

После `helm uninstall` в namespace остаются PVC `data-postgres-postgresql-0`, который Kubernetes сохраняет после
удаления StatefulSet, и Secret `user-service-db-credentials`, помеченный `helm.sh/resource-policy: keep`.
Повторная установка подключается к той же базе: пароль в ней не меняется, пользователи остаются.


### Удаление стенда из чарта
Удаление с сохранением данных
```shell
helm --kube-context minikube uninstall user-service -n otus-microservices-15
kubectl --context minikube -n otus-microservices-15 get pvc,secret
helm --kube-context minikube install user-service ./user-service-chart -n otus-microservices-15 --wait --timeout 5m
```

Удалить всё, включая базу данных и её данные: вместе с namespace удаляется PVC.
```shell
helm --kube-context minikube uninstall postgres -n otus-microservices-15
kubectl --context minikube delete namespace otus-microservices-15
```

## Сервис user-service на манифестах Kubernetes
### Состав
* [user-service-chart/](user-service-chart/) - автономный Helm-чарт: приложение, PostgreSQL (подчарт), Secret, миграции и Ingress
* [user-service/](user-service/) - сервис на Go: код, тесты, миграции, Dockerfile, Makefile  
* [user-service/api/openapi.yaml](user-service/api/openapi.yaml) - контракт API с теми кодами ответов, которые возвращает сервис  
* [k8s/](k8s/) - манифесты Kubernetes  
* [postgres/values.yaml](postgres/values.yaml) - values для чарта PostgreSQL 
* [otus-lesson15.postman_collection.json](otus-lesson15.postman_collection.json) - коллекция Postman, базовый URL `http://arch.homework`  

## Манифесты
* [00-namespace.yaml](k8s/00-namespace.yaml) - namespace `otus-microservices-15`.
* [10-configmap.yaml](k8s/10-configmap.yaml) - ConfigMap `user-service-config`: порт, уровень логирования,
  адрес базы данных, имя базы и имя пользователя. Подключается к Deployment через `envFrom`.
* [10-secret.yaml](k8s/10-secret.yaml) - Secret `user-service-db-credentials` с ключами `postgres-password`
  и `password`. Его используют чарт PostgreSQL, Deployment и Job миграций. Значения учебные и годятся
  только для локального minikube: в реальном окружении Secret с паролями в git не хранят, для этого есть
  External Secrets, Sealed Secrets или SOPS.
* [20-migrate-job.yaml](k8s/20-migrate-job.yaml) - Job `user-service-migrate`: запускает `migrate up` из образа
  сервиса. Пароль передаётся переменной окружения `PGPASSWORD` и не попадает в строку запуска процесса.
* [30-deployment.yaml](k8s/30-deployment.yaml) - Deployment `user-service-deployment`: 2 реплики, liveness `/health`,
  readiness `/ready`, requests и limits, запуск не от root с файловой системой только для чтения.
* [30-service.yaml](k8s/30-service.yaml) - ClusterIP `user-service-svc`, порт 80 -> 8000.
* [30-ingress.yaml](k8s/30-ingress.yaml) - Ingress `user-service-ingress` с host `arch.homework` и путём `/api/v1`.
  Rewrite не нужен: сервис сам обслуживает этот префикс.


## Подготовка стенда

Minikube и контроллер ingress - как в [lesson 12](../../lesson12/hw/homework.md):

```shell
minikube start --driver=docker
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx/
helm repo update
helm install nginx ingress-nginx/ingress-nginx -n ingress-nginx --create-namespace --set controller.hostPort.enabled=true --set controller.service.type=NodePort
```

В `/etc/hosts` адрес minikube сопоставлен с именем `arch.homework`: `192.168.49.2  arch.homework`.

## Установка базы данных
Пароли чарт берёт из существующего Secret, поэтому namespace, ConfigMap и Secret нужно создать до установки чарта:

```shell
kubectl --context minikube apply -f k8s/00-namespace.yaml -f k8s/10-configmap.yaml -f k8s/10-secret.yaml
helm --kube-context minikube install postgres oci://registry-1.docker.io/bitnamicharts/postgresql --version 18.12.34 -n otus-microservices-15 -f postgres/values.yaml
kubectl --context minikube -n otus-microservices-15 rollout status statefulset/postgres-postgresql --timeout=240s
```

В [postgres/values.yaml](postgres/values.yaml):

* `architecture: standalone` - один экземпляр без репликации;
* `auth.username: app` и `auth.database: users` - пользователь и база для сервиса;
* `auth.existingSecret: user-service-db-credentials` - пароли берутся из Secret, в values их нет;
* `primary.persistence.size: 1Gi` и ресурсы под учебный стенд;
* `image.digest` - у образа `bitnami/postgresql` нет семантических тегов, чарт по умолчанию ставит `latest`.
  Зафиксирован digest образа PostgreSQL 18.7.0, чтобы установка была воспроизводимой.

Получается PostgreSQL 18.7 с сервисом `postgres-postgresql:5432`, пользователь `app`, база `users`.

## Применение первоначальных миграций

```shell
kubectl --context minikube apply -f k8s/20-migrate-job.yaml
kubectl --context minikube -n otus-microservices-15 wait --for=condition=complete job/user-service-migrate --timeout=180s
kubectl --context minikube -n otus-microservices-15 logs job/user-service-migrate
```

```
job.batch/user-service-migrate condition met
2026/12/15 12:14:24 Start buffering 1/u create_users
2026/12/15 12:14:24 Read and execute 1/u create_users
2026/12/15 12:14:24 Finished 1/u create_users (read 2.129637ms, ran 4.438455ms)
2026/12/15 12:14:24 Finished after 8.011398ms
2026/12/15 12:14:24 Closing source and database
```

Миграция `000001_create_users` создаёт таблицу `users`. `migrate` ведёт учёт версий в таблице
`schema_migrations`, поэтому повторный запуск безопасен: в логе будет `no change`.
Законченный Job повторно не выполняется, так что для нового запуска его нужно сначала удалить:
`kubectl --context minikube -n otus-microservices-15 delete job user-service-migrate`.

## Запуск приложения

Одна команда применяет манифесты в нужном порядке. Порядок задают числовые префиксы имён файлов,
kubectl обходит каталог по алфавиту:

```shell
kubectl --context minikube apply -f k8s/
kubectl --context minikube -n otus-microservices-15 rollout status deployment/user-service-deployment --timeout=120s
```

```
namespace/otus-microservices-15 unchanged
configmap/user-service-config unchanged
secret/user-service-db-credentials configured
job.batch/user-service-migrate created
deployment.apps/user-service-deployment created
ingress.networking.k8s/user-service-ingress created
service/user-service-svc created
deployment "user-service-deployment" successfully rolled out
```

Job миграций и Deployment создаются одной командой и стартуют параллельно. Это безопасно: readiness
возвращает 503, пока таблицы `users` нет, и трафик идёт только к подам, для которых миграции уже применены.


## Тестирование

Несколько запросов curl через Ingress:

```shell
curl -i -X POST -H 'Content-Type: application/json' \
  -d '{"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}' \
  http://arch.homework/api/v1/user
curl -i http://arch.homework/api/v1/user/1
curl -i -X PUT -H 'Content-Type: application/json' \
  -d '{"firstName":"Julie","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71004242424"}' \
  http://arch.homework/api/v1/user/1
curl -i -X DELETE http://arch.homework/api/v1/user/1
curl -i http://arch.homework/api/v1/user/1
```

```
HTTP/1.1 201 Created
Location: /api/v1/user/1
{"id":1,"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}

HTTP/1.1 200 OK
{"id":1,"username":"johndoe589","firstName":"John","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71002003040"}

HTTP/1.1 200 OK
{"id":1,"username":"johndoe589","firstName":"Julie","lastName":"Doe","email":"bestjohn@doe.com","phone":"+71004242424"}

HTTP/1.1 204 No Content

HTTP/1.1 404 Not Found
{"code":404,"message":"user not found"}
```

Коллекция Postman: [otus-lesson15.postman_collection.json](otus-lesson15.postman_collection.json).

```shell
docker run --rm --network host -v "$PWD":/etc/newman:Z docker.io/postman/newman:6-alpine run otus-lesson15.postman_collection.json
```

Полный вывод - в [newman-run.txt](newman-run.txt), итог:

```
│              iterations │                1 │               0 │
│                requests │               13 │               0 │
│            test-scripts │               11 │               0 │
│      prerequest-scripts │                1 │               0 │
│              assertions │               24 │               0 │
```

