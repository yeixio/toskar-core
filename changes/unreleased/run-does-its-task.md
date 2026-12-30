### Fixed

- **An automation made in chat does its task.** Asked to "tell me one fun fact every day at 9 AM", its run could answer that it couldn't set up the schedule, instead of telling the fact. A run now knows it is the scheduled run, and can't schedule another. Your own time zone after the time, such as "9 AM AKST", no longer ends up in the automation's name and task.
- **Missing notifications on one device show in the log.** When one phone took a notification and another couldn't, nothing said so.
